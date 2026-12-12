package capture

import (
	"context"
	"net/http"
	"net/http/httptest"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"syscall"
	"testing"
	"time"
)

func TestConfigFromEnv(t *testing.T) {
	t.Setenv("CAPTURE_URL", "")
	if _, err := FromEnv(); err == nil {
		t.Fatal("no URL: want an error")
	}
	t.Setenv("CAPTURE_URL", "http://ws4kp:8080/?kiosk=true")
	t.Setenv("CAPTURE_FPS", "60")
	if _, err := FromEnv(); err == nil {
		t.Fatal("60 fps: want an error")
	}
	t.Setenv("CAPTURE_FPS", "")
	t.Setenv("CAPTURE_MODE", "cold")
	t.Setenv("CAPTURE_IDLE", "90s")
	c, err := FromEnv()
	if err != nil || c.Warm || c.Idle != 90*time.Second || c.FPS != 10 || c.Width != 640 || c.Preset != "superfast" || c.Quality != 75 || c.HWAccel != "" {
		t.Fatalf("config = %+v, %v", c, err)
	}
}

// The ffmpeg command: frames on stdin, music when there's a folder, silence
// otherwise, HLS out.
func TestEncoderArgs(t *testing.T) {
	dir := t.TempDir()
	cfg := Config{FPS: 10, Width: 641, Height: 480, BitrateK: 1500, Preset: "superfast"}
	args, err := encoderArgs(cfg, dir)
	if err != nil {
		t.Fatal(err)
	}
	s := strings.Join(args, " ")
	for _, want := range []string{"-f image2pipe -framerate 10 -c:v mjpeg -i pipe:0", "anullsrc", "scale=640:480:flags=bicubic:force_original_aspect_ratio=decrease,pad=640:480:-1:-1,setsar=1", "-g 20", "-hls_time 2", filepath.Join(dir, "stream.m3u8")} {
		if !strings.Contains(s, want) {
			t.Errorf("args lack %q:\n%s", want, s)
		}
	}
	if !strings.Contains(s, "-c:v libx264 -preset superfast") {
		t.Errorf("software args lack the preset:\n%s", s)
	}
	hw, _ := encoderArgs(Config{FPS: 10, Width: 640, Height: 480, BitrateK: 1500, HWAccel: "vaapi", VAAPI: "/dev/dri/renderD128"}, dir)
	if hs := strings.Join(hw, " "); !strings.Contains(hs, "-vaapi_device /dev/dri/renderD128 -analyzeduration") || !strings.Contains(hs, "hwupload -c:v h264_vaapi") {
		t.Errorf("vaapi args:\n%s", hs)
	}
	music := t.TempDir()
	if _, err := encoderArgs(Config{FPS: 10, Width: 640, Height: 480, BitrateK: 1500, Music: music}, dir); err == nil {
		t.Fatal("an empty music folder: want an error")
	}
	_ = os.WriteFile(filepath.Join(music, "it's jazz.mp3"), []byte("x"), 0o644)
	_ = os.WriteFile(filepath.Join(music, "notes.txt"), []byte("x"), 0o644)
	args, err = encoderArgs(Config{FPS: 10, Width: 640, Height: 480, BitrateK: 1500, Music: music}, dir)
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(strings.Join(args, " "), "-stream_loop -1 -f concat") {
		t.Fatalf("music args: %v", args)
	}
	list, _ := os.ReadFile(filepath.Join(dir, "music.txt"))
	if got := strings.TrimSpace(string(list)); got != `file '`+filepath.Join(music, `it'\''s jazz.mp3`)+`'` {
		t.Fatalf("list = %s", got)
	}
}

// Stopping a process tree pauses the children too, and resuming brings them back.
func TestStopAndResumeTree(t *testing.T) {
	cmd := exec.Command("sh", "-c", "sleep 30 & sleep 30 & wait")
	if err := cmd.Start(); err != nil {
		t.Skip("no sh:", err)
	}
	defer func() { _ = cmd.Process.Kill(); _ = cmd.Wait() }()
	time.Sleep(200 * time.Millisecond)
	tree := processTree(cmd.Process.Pid)
	if len(tree) < 3 {
		t.Fatalf("tree = %v, want the shell and two sleeps", tree)
	}
	state := func(pid int) byte {
		b, _ := os.ReadFile(filepath.Join("/proc", strconv.Itoa(pid), "stat"))
		s := string(b)
		return s[strings.LastIndex(s, ")")+2]
	}
	if err := stopTree(cmd.Process.Pid); err != nil {
		t.Fatal(err)
	}
	time.Sleep(100 * time.Millisecond) // signals land asynchronously
	for _, p := range tree {
		if st := state(p); st != 'T' && st != 't' {
			t.Errorf("pid %d is %c after stop, want T", p, st)
		}
	}
	if err := contTree(cmd.Process.Pid); err != nil {
		t.Fatal(err)
	}
	time.Sleep(50 * time.Millisecond)
	for _, p := range tree {
		if st := state(p); st == 'T' {
			t.Errorf("pid %d still stopped after resume", p)
		}
	}
	_ = syscall.Kill(cmd.Process.Pid, syscall.SIGKILL)
}

// A Chromium that stops answering mustn't hang the server: it's closed, the
// health check still answers, and the next viewer gets a new one.
func TestUnresponsiveBrowser(t *testing.T) {
	var chrome string
	for _, name := range []string{os.Getenv("CAPTURE_CHROME"), "google-chrome", "chromium", "chromium-browser"} {
		if p, err := exec.LookPath(name); err == nil {
			chrome = p
			break
		}
	}
	if chrome == "" {
		t.Skip("no Chromium")
	}
	web := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		w.Header().Set("Content-Type", "text/html")
		_, _ = w.Write([]byte("<body>hello</body>"))
	}))
	defer web.Close()
	// "true" stands in for ffmpeg: it exits at once, so reap stops the stream.
	s := NewServer(Config{URL: web.URL, Width: 640, Height: 480, FPS: 10, Quality: 75, Warm: true,
		Idle: time.Minute, Reload: time.Minute, Chrome: chrome, FFmpeg: "true", Dir: t.TempDir()})
	defer s.browser.Close()
	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Minute)
	defer cancel()
	enc, err := s.start(ctx)
	if err != nil {
		t.Fatal(err)
	}
	<-enc.exited
	s.enc = enc

	pid, err := s.browser.pidLocked()
	if err != nil {
		t.Fatal(err)
	}
	if err := stopTree(pid); err != nil {
		t.Fatal(err)
	}
	reaped := make(chan struct{})
	go func() { s.reap(); close(reaped) }()
	select {
	case <-reaped:
	case <-time.After(replyTimeout + 15*time.Second):
		_ = contTree(pid)
		t.Fatal("stopping the stream hung on a browser that doesn't answer")
	}
	if s.browser.Alive() {
		t.Error("the unresponsive browser was kept")
	}
	rec := httptest.NewRecorder()
	s.Handler().ServeHTTP(rec, httptest.NewRequest("GET", "/health", nil))
	if !strings.Contains(rec.Body.String(), `"idle"`) {
		t.Errorf("health = %s", rec.Body)
	}
	if enc, err = s.start(ctx); err != nil {
		t.Fatal("the next viewer:", err)
	}
	enc.Stop()
}
