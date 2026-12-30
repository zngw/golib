package log

import (
	"bytes"
	"os"
	"testing"
	"time"
)

func TestValidateAndUpdateOptions(t *testing.T) {
	if err := ValidateOption(Option{LogLevel: "bad"}); err == nil {
		t.Fatal("invalid LogLevel should return error")
	}
	if err := ValidateOption(Option{MaxDays: -1}); err == nil {
		t.Fatal("negative MaxDays should return error")
	}
	if err := ValidateOption(Option{LogLevel: "info", MaxDays: 1}); err != nil {
		t.Fatalf("valid option rejected: %v", err)
	}

	l := New(Option{LogLevel: "info"})
	if err := l.UpdateOptions(Option{LogLevel: "bad"}); err == nil {
		t.Fatal("UpdateOptions invalid level should return error")
	}
	l.mu.RLock()
	lvl := l.level
	l.mu.RUnlock()
	if lvl != LevelInfo {
		t.Fatalf("invalid update changed level to %v", lvl)
	}

	if err := l.UpdateOptions(Option{LogLevel: "debug", MaxDays: 3}); err != nil {
		t.Fatalf("UpdateOptions valid: %v", err)
	}
	l.mu.RLock()
	lvl = l.level
	l.mu.RUnlock()
	if lvl != LevelDebug {
		t.Fatalf("level = %v, want debug", lvl)
	}
}

func TestConsoleColorOutput(t *testing.T) {
	var buf bytes.Buffer
	cw := &consoleWriter{
		cfg: consoleConfig{Colorful: true},
		w:   &buf,
	}

	line := []byte("2026-01-01 00:00:00.000 [I] hello\n")
	if _, err := cw.WriteLog(line, LevelInfo); err != nil {
		t.Fatal(err)
	}
	want := "2026-01-01 00:00:00.000 \033[1;34m[I] \033[0mhello\n"
	if buf.String() != want {
		t.Fatalf("colored output = %q, want %q", buf.String(), want)
	}

	// 复用内部缓冲后再次写普通等级不能残留旧内容
	buf.Reset()
	trace := []byte("2026-01-01 00:00:00.000 [T] trace\n")
	if _, err := cw.WriteLog(trace, LevelTrace); err != nil {
		t.Fatal(err)
	}
	if buf.String() != string(trace) {
		t.Fatalf("trace output = %q, want %q", buf.String(), trace)
	}
}

// 过期备份清理按小时节流，频繁轮转时不会反复扫描目录
func TestRotateCleanupThrottled(t *testing.T) {
	fw := newTestWriter(t, rotateFileModeDaily)
	fw.cfg.MaxDays = 1
	t.Cleanup(func() { _ = fw.Close() })

	if err := os.MkdirAll(fw.dir(), 0o755); err != nil {
		t.Fatal(err)
	}
	old1 := fw.backupName(fw.cfg.FileName, time.Now().Add(-48*time.Hour))
	if err := os.WriteFile(old1, []byte("x"), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := fw.Rotate(); err != nil {
		t.Fatalf("first rotate: %v", err)
	}
	if _, err := os.Stat(old1); !os.IsNotExist(err) {
		t.Fatalf("expired backup not removed on first rotate: %v", err)
	}

	old2 := fw.backupName(fw.cfg.FileName, time.Now().Add(-72*time.Hour))
	if err := os.WriteFile(old2, []byte("x"), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := fw.Rotate(); err != nil {
		t.Fatalf("second rotate: %v", err)
	}
	if _, err := os.Stat(old2); err != nil {
		t.Fatalf("cleanup should be throttled within an hour: %v", err)
	}
}
