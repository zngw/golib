package log

import (
	"bytes"
	"fmt"
	"io"
	"regexp"
	"strings"
	"sync"
	"testing"
	"time"
)

type memWriter struct {
	mu  sync.Mutex
	buf bytes.Buffer
}

func (m *memWriter) Write(p []byte) (int, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	return m.buf.Write(p)
}

func (m *memWriter) String() string {
	m.mu.Lock()
	defer m.mu.Unlock()
	return m.buf.String()
}

// memLogWriter 同时实现 io.Writer 与 writer，用来分别覆盖两条写路径
type memLogWriter struct {
	memWriter
}

func (m *memLogWriter) WriteLog(p []byte, _ Level) (int, error) { return m.Write(p) }
func (m *memLogWriter) CloseLog() error                         { return nil }

func newTestLogger(out io.Writer, caller bool) *Logger {
	return &Logger{
		out:           out,
		level:         LevelTrace,
		callerEnabled: caller,
	}
}

var lineRe = regexp.MustCompile(`^\d{4}-\d{2}-\d{2} \d{2}:\d{2}:\d{2}\.\d{3} \[I\] `)

// 非 writer 路径（裸 io.Writer）输出格式
func TestLogLineFormatGeneric(t *testing.T) {
	w := &memWriter{}
	l := newTestLogger(w, false)

	l.Info("hello %d", 42)
	l.Info("plain")
	l.Info("tagged", "body %s", "x")

	lines := strings.Split(strings.TrimSuffix(w.String(), "\n"), "\n")
	if len(lines) != 3 {
		t.Fatalf("want 3 lines, got %d: %q", len(lines), w.String())
	}
	for i, line := range lines {
		if !lineRe.MatchString(line) {
			t.Fatalf("line %d format mismatch: %q", i, line)
		}
	}

	if got := lineRe.ReplaceAllString(lines[0], ""); got != "hello 42" {
		t.Fatalf("msg = %q", got)
	}
	if got := lineRe.ReplaceAllString(lines[1], ""); got != "plain" {
		t.Fatalf("msg = %q", got)
	}
	if got := lineRe.ReplaceAllString(lines[2], ""); got != "[tagged] body x" {
		t.Fatalf("tag msg = %q", got)
	}
}

// writer 路径与裸 io.Writer 路径输出必须一致（除时间戳）
func TestLogLineFormatWriterPathMatchesGeneric(t *testing.T) {
	gw := &memWriter{}
	lw := &memLogWriter{}

	newTestLogger(gw, false).Info("same %v", 1)
	newTestLogger(lw, false).Info("same %v", 1)

	gen := gw.String()
	wm := lw.String()
	if len(gen) < 25 || len(wm) < 25 {
		t.Fatalf("unexpected output: %q / %q", gen, wm)
	}
	if gen[24:] != wm[24:] {
		t.Fatalf("writer path mismatch:\n generic=%q\n writer =%q", gen[24:], wm[24:])
	}
}

func TestLogLineFormatWithCaller(t *testing.T) {
	w := &memWriter{}
	l := newTestLogger(w, true)
	l.Info("with caller")

	line := strings.TrimSuffix(w.String(), "\n")
	if !regexp.MustCompile(`\[log_test\.go:\d+\] with caller$`).MatchString(line) {
		t.Fatalf("caller prefix missing: %q", line)
	}
}

// 并发写同一个 Logger：行不能交错、不能丢失
func TestConcurrentLoggingIntegrity(t *testing.T) {
	w := &memLogWriter{}
	l := newTestLogger(w, false)

	const goroutines = 8
	const perG = 500
	var wg sync.WaitGroup
	for g := 0; g < goroutines; g++ {
		wg.Add(1)
		go func(g int) {
			defer wg.Done()
			for i := 0; i < perG; i++ {
				l.Info("g=%d i=%d", g, i)
			}
		}(g)
	}
	wg.Wait()

	out := w.String()
	lines := strings.Split(strings.TrimSuffix(out, "\n"), "\n")
	if len(lines) != goroutines*perG {
		t.Fatalf("want %d lines, got %d", goroutines*perG, len(lines))
	}
	for i, line := range lines {
		if !lineRe.MatchString(line) {
			t.Fatalf("line %d corrupted: %q", i, line)
		}
	}
}

// 时间戳必须精确到毫秒且与真实时间接近
func TestTimestampAccuracy(t *testing.T) {
	w := &memWriter{}
	l := newTestLogger(w, false)

	before := time.Now()
	l.Info("ts")
	after := time.Now()

	line := strings.TrimSuffix(w.String(), "\n")
	stamp := line[:23]
	parsed, err := time.ParseInLocation("2006-01-02 15:04:05.000", stamp, time.Local)
	if err != nil {
		t.Fatalf("parse %q: %v", stamp, err)
	}
	if parsed.Before(before.Truncate(time.Millisecond)) || parsed.After(after.Add(time.Millisecond)) {
		t.Fatalf("timestamp %v out of range [%v, %v]", parsed, before, after)
	}
}

// 同一秒内多次调用，秒级前缀必须稳定；跨秒要能刷新
func TestTimestampCacheRefreshes(t *testing.T) {
	w := &memWriter{}
	l := newTestLogger(w, false)

	l.Info("a")
	first := w.String()[:19]

	prev := len(w.String())
	l.Info("b")
	second := w.String()[prev:][:19]

	if first != second {
		t.Fatalf("timestamp prefix changed within a second: %q vs %q", first, second)
	}

	// 直接验证缓存键是秒：构造两个不同秒的时间点
	a := string(appendTimestamp(nil, time.Unix(1000, 0))[:19])
	b := string(appendTimestamp(nil, time.Unix(1001, 0))[:19])
	if a == b {
		t.Fatalf("timestamp cache did not refresh on second change: %q", a)
	}
}

func TestAppendPad(t *testing.T) {
	cases := []struct {
		v     uint64
		width int
		want  string
	}{
		{0, 3, "000"},
		{5, 8, "00000005"},
		{42, 8, "00000042"},
		{1234567890, 3, "1234567890"}, // 超过宽度不截断
	}
	for _, c := range cases {
		if got := string(appendPad(nil, c.v, c.width)); got != c.want {
			t.Fatalf("appendPad(%d,%d) = %q, want %q", c.v, c.width, got, c.want)
		}
	}
}

// appendMessage 的行为要跟旧实现（fmt.Sprintf/fmt.Sprint）一致
func TestAppendMessageParity(t *testing.T) {
	cases := []struct {
		template string
		args     []any
	}{
		{"", nil},
		{"plain", nil},
		{"%s=%d", []any{"k", 1}},
		{"", []any{"only-string"}},
		{"", []any{1, 2}},
		{"", []any{}},
		{"a %v b", []any{3.5}},
	}
	for _, c := range cases {
		var want string
		switch {
		case len(c.args) == 0:
			want = c.template
		case c.template != "":
			want = fmt.Sprintf(c.template, c.args...)
		case len(c.args) == 1 && isString(c.args[0]):
			want = c.args[0].(string)
		default:
			want = fmt.Sprint(c.args...)
		}
		if got := string(appendMessage(nil, c.template, c.args)); got != want {
			t.Fatalf("appendMessage(%q,%v) = %q, want %q", c.template, c.args, got, want)
		}
	}
}

func isString(v any) bool {
	_, ok := v.(string)
	return ok
}
