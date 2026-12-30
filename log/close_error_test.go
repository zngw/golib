package log

import (
	"errors"
	"os"
	"path/filepath"
	"testing"
	"time"
)

type failingWriter struct {
	err error
}

func (f failingWriter) Write(p []byte) (int, error) {
	return 0, f.err
}

type errLogWriter struct {
	writeErr error
	closeErr error
	closed   int
}

func (e *errLogWriter) WriteLog(p []byte, _ Level) (int, error) {
	return len(p), e.writeErr
}

func (e *errLogWriter) Write(p []byte) (int, error) {
	return len(p), e.writeErr
}

func (e *errLogWriter) CloseLog() error {
	e.closed++
	return e.closeErr
}

// 写入失败应通过 OnError 回调上报，且回调中可以安全重入 Logger 方法（不能在锁内回调）
func TestWriteErrorReportedViaOnError(t *testing.T) {
	wantErr := errors.New("write failed")
	got := make(chan error, 1)
	var l *Logger
	l = New(Option{
		OnError: func(err error) {
			got <- err
			_ = l.Close()
		},
	})
	l.mu.Lock()
	l.out = failingWriter{err: wantErr}
	l.mu.Unlock()

	done := make(chan struct{})
	go func() {
		l.Info("boom")
		close(done)
	}()

	select {
	case <-done:
	case <-time.After(2 * time.Second):
		t.Fatal("OnError 回调中重入 Logger 发生死锁")
	}

	select {
	case err := <-got:
		if !errors.Is(err, wantErr) {
			t.Fatalf("OnError err = %v, want %v", err, wantErr)
		}
	default:
		t.Fatal("写入错误未触发 OnError")
	}
}

func TestWithOptionsCloseOldWriterReportsError(t *testing.T) {
	wantErr := errors.New("close failed")
	ew := &errLogWriter{closeErr: wantErr}
	got := make(chan error, 1)
	l := New(Option{
		OnError: func(err error) { got <- err },
	})
	l.mu.Lock()
	l.out = ew
	l.mu.Unlock()

	l.WithOptions(Option{LogPath: "console"})

	select {
	case err := <-got:
		if !errors.Is(err, wantErr) {
			t.Fatalf("OnError err = %v, want %v", err, wantErr)
		}
	default:
		t.Fatal("关闭旧 writer 失败未触发 OnError")
	}
	if ew.closed != 1 {
		t.Fatalf("old writer closed %d times, want 1", ew.closed)
	}
}

// Close 后停止写入并关闭文件，可重复调用；再次 WithOptions 可重新启用
func TestLoggerCloseStopsWritingAndCanReopen(t *testing.T) {
	path := filepath.Join(t.TempDir(), "close.log")
	l := New(Option{LogPath: path, LogLevel: "trace"})
	l.Info("first line")

	if err := l.Close(); err != nil {
		t.Fatalf("Close: %v", err)
	}
	if err := l.Close(); err != nil {
		t.Fatalf("second Close: %v", err)
	}

	info1, err := os.Stat(path)
	if err != nil {
		t.Fatal(err)
	}
	l.Info("after close should be ignored")
	info2, err := os.Stat(path)
	if err != nil {
		t.Fatal(err)
	}
	if info2.Size() != info1.Size() {
		t.Fatalf("Close 后仍有日志写入: size %d -> %d", info1.Size(), info2.Size())
	}

	// WithOptions 重新启用
	l.WithOptions(Option{LogPath: path, LogLevel: "trace"})
	l.Info("reopened")
	info3, err := os.Stat(path)
	if err != nil {
		t.Fatal(err)
	}
	if info3.Size() <= info2.Size() {
		t.Fatalf("WithOptions 未重新启用日志: size %d -> %d", info2.Size(), info3.Size())
	}
	if err := l.Close(); err != nil {
		t.Fatalf("Close after reopen: %v", err)
	}
}

// New() 与 New(Option{}) 应使用一致的默认配置
func TestNewDefaultsMatchEmptyOption(t *testing.T) {
	l1 := New()
	l2 := New(Option{})

	check := []struct {
		name string
		f    func(*Logger) any
	}{
		{"level", func(l *Logger) any { return l.level }},
		{"callerEnabled", func(l *Logger) any { return l.callerEnabled }},
		{"callerSkip", func(l *Logger) any { return l.callerSkip }},
		{"tagsLen", func(l *Logger) any { return len(l.tags) }},
		{"outType", func(l *Logger) any { return l.out.(*consoleWriter).cfg.Colorful }},
	}
	for _, c := range check {
		l1.mu.RLock()
		v1 := c.f(l1)
		l1.mu.RUnlock()
		l2.mu.RLock()
		v2 := c.f(l2)
		l2.mu.RUnlock()
		if v1 != v2 {
			t.Fatalf("%s: New() = %v, New(Option{}) = %v", c.name, v1, v2)
		}
	}
}
