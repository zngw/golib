package log

import (
	"bytes"
	"io"
	"os"
	"sync"
)

// brush is a color join function
type brush func(string) string

// newBrush returns a fix color Brush
func newBrush(color string) brush {
	pre := "\033["
	reset := "\033[0m"
	return func(text string) string {
		return pre + color + "m" + text + reset
	}
}

func emptyBrush(text string) string {
	return text
}

var colors = []brush{
	emptyBrush,       // Trace              No Color
	newBrush("1;36"), // Debug              Light Cyan
	newBrush("1;34"), // Info 				Blue
	newBrush("1;33"), // Warn               Yellow
	newBrush("1;31"), // Error              Red
}

func colorBrushByLevel(level Level) brush {
	switch level {
	case LevelTrace:
		return colors[0]
	case LevelDebug:
		return colors[1]
	case LevelInfo:
		return colors[2]
	case LevelWarn:
		return colors[3]
	case LevelError:
		return colors[4]
	default:
		return colors[2]
	}
}

func colorCodeByLevel(level Level) string {
	switch level {
	case LevelTrace:
		return ""
	case LevelDebug:
		return "1;36"
	case LevelInfo:
		return "1;34"
	case LevelWarn:
		return "1;33"
	case LevelError:
		return "1;31"
	default:
		return "1;34"
	}
}

var levelPrefixBytes = [...][]byte{
	nil,
	[]byte("[T] "),
	[]byte("[D] "),
	[]byte("[I] "),
	[]byte("[W] "),
	[]byte("[E] "),
}

func colorPrefixByLevel(level Level) []byte {
	if int(level) > 0 && int(level) < len(levelPrefixBytes) {
		return levelPrefixBytes[level]
	}
	return nil
}

var _ io.Writer = (*consoleWriter)(nil)

type consoleConfig struct {
	Colorful bool
}

type consoleWriter struct {
	cfg consoleConfig
	mu  sync.Mutex
	w   io.Writer
	buf []byte // 复用彩色输出缓冲（受 mu 保护）
}

func newConsoleWriter(cfg consoleConfig) io.Writer {
	return &consoleWriter{
		cfg: cfg,
		w:   os.Stdout,
	}
}

func (cw *consoleWriter) Write(p []byte) (n int, err error) {
	cw.mu.Lock()
	defer cw.mu.Unlock()
	return cw.w.Write(p)
}

func (cw *consoleWriter) WriteLog(p []byte, level Level) (n int, err error) {
	cw.mu.Lock()
	defer cw.mu.Unlock()

	if cw.cfg.Colorful {
		code := colorCodeByLevel(level)
		prefix := colorPrefixByLevel(level)
		if code != "" && len(prefix) > 0 {
			if idx := bytes.Index(p, prefix); idx >= 0 {
				cw.buf = cw.buf[:0]
				cw.buf = append(cw.buf, p[:idx]...)
				cw.buf = append(cw.buf, "\033["...)
				cw.buf = append(cw.buf, code...)
				cw.buf = append(cw.buf, 'm')
				cw.buf = append(cw.buf, prefix...)
				cw.buf = append(cw.buf, "\033[0m"...)
				cw.buf = append(cw.buf, p[idx+len(prefix):]...)
				return cw.w.Write(cw.buf)
			}
		}
	}
	return cw.w.Write(p)
}

func (cw *consoleWriter) CloseLog() error {
	return nil
}
