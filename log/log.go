package log

import (
	"fmt"
	"io"
	"os"
	"path"
	"runtime"
	"strings"
	"sync"
	"sync/atomic"
	"time"
)

type writer interface {
	WriteLog([]byte, Level) (n int, err error)
	CloseLog()
}

var defaultWriter = os.Stdout

type Logger struct {
	outMu sync.Mutex
	out   io.Writer

	level         Level
	tags          tags
	colorful      bool
	callerEnabled bool
	callerSkip    int
}

// New 新建日志对象， 使用`opt ...`的目的是为了让New可以缺省参数使用，实际只使用到了opt[0]
func New(opt ...Option) *Logger {
	l := &Logger{}

	if len(opt) > 0 {
		l.WithOptions(opt[0])
	}

	if l.out == nil {
		l.out = defaultWriter
	}
	if l.level == 0 {
		l.level = LevelTrace
	}
	return l
}

// WithOptions 修改当前的日志配置
func (l *Logger) WithOptions(opt Option) {
	if l.out == nil || opt.LogPath != "" {
		if l.out != nil {
			if lw, ok := l.out.(writer); ok {
				lw.CloseLog()
			}
		}

		if opt.LogPath == "" || opt.LogPath == "console" {
			l.out = newConsoleWriter(consoleConfig{
				Colorful: !opt.DisableLogColor,
			})
		} else {
			writer := newRotateFileWriter(rotateFileConfig{
				FileName: opt.LogPath,
				Mode:     rotateFileModeDaily,
				MaxDays:  opt.MaxDays,
				MaxSize:  opt.MaxFileSize,
			})
			writer.Init()
			l.out = writer
		}
	}

	if opt.LogLevel != "" {
		level, err := parseLevel(opt.LogLevel)
		if err == nil {
			l.level = level
		}
	}

	l.tags = parseTags(opt.Tags)
	l.callerEnabled = !opt.DisableCaller
	if opt.CallerSkip > 0 {
		l.callerSkip = opt.CallerSkip
	}
	return
}

func (l *Logger) clone() *Logger {
	clone := &Logger{
		out:           l.out,
		level:         l.level,
		callerEnabled: l.callerEnabled,
		callerSkip:    l.callerSkip,
	}
	return clone
}

func (l *Logger) log(level Level, offset int, msg string, args ...any) {
	show := l.level.Enabled(level)
	if !show {
		return
	}

	tag := ""
	if len(args) > 0 && strings.Count(msg, "%")-strings.Count(msg, "%%")*2 == 0 {
		// 大于一个参数，有占位符
		if str, ok := args[0].(string); ok {
			tag = msg
			msg = str
			args = args[1:]
		}
	}

	tag, show = l.tags.GetTag(tag)
	if !show {
		return
	}

	caller := ""
	if l.callerEnabled {
		caller = getCallerPrefix(3 + l.callerSkip + offset)
	}

	bufp := lineBufPool.Get().(*[]byte)
	buf := (*bufp)[:0]
	buf = appendTimestamp(buf, time.Now())
	buf = append(buf, level.LogPrefix()...)
	buf = append(buf, caller...)
	buf = append(buf, tag...)
	buf = appendMessage(buf, msg, args)
	buf = append(buf, '\n')

	// writer 实现内部已经串行化（rotateFileWriter/consoleWriter 各自持有锁），
	// 这里不再套一层 outMu，避免每条日志两次加锁
	if lw, ok := l.out.(writer); ok {
		_, _ = lw.WriteLog(buf, level)
	} else {
		l.outMu.Lock()
		_, _ = l.out.Write(buf)
		l.outMu.Unlock()
	}

	*bufp = buf[:0]
	lineBufPool.Put(bufp)
}

func (l *Logger) Error(format string, v ...any) {
	l.log(LevelError, 0, format, v...)
}

func (l *Logger) Warn(format string, v ...any) {
	l.log(LevelWarn, 0, format, v...)
}

func (l *Logger) Info(format string, v ...any) {
	l.log(LevelInfo, 0, format, v...)
}

func (l *Logger) Debug(format string, v ...any) {
	l.log(LevelDebug, 0, format, v...)
}

func (l *Logger) Trace(format string, v ...any) {
	l.log(LevelTrace, 0, format, v...)
}

func (l *Logger) Log(level Level, offset int, msg string, args ...any) {
	l.log(level, offset, msg, args...)
}

// lineBufPool 复用行缓冲，避免每条日志都分配 []byte
var lineBufPool = sync.Pool{
	New: func() any {
		b := make([]byte, 0, 256)
		return &b
	},
}

const timeLayout = "2006-01-02 15:04:05"

type timeCacheEntry struct {
	sec  int64
	text string
}

// timeCache 缓存当前这一秒的时间前缀；时间格式化是每条日志里最贵的固定开销之一
var timeCache atomic.Pointer[timeCacheEntry]

// appendTimestamp 追加 "2006-01-02 15:04:05.000 "，
// 其中秒级部分每秒只格式化一次，毫秒部分现算
func appendTimestamp(dst []byte, now time.Time) []byte {
	sec := now.Unix()
	entry := timeCache.Load()
	if entry == nil || entry.sec != sec {
		entry = &timeCacheEntry{sec: sec, text: now.Format(timeLayout)}
		timeCache.Store(entry)
	}
	dst = append(dst, entry.text...)
	dst = append(dst, '.')
	dst = appendPad(dst, uint64(now.Nanosecond()/1e6), 3)
	return append(dst, ' ')
}

// appendPad 追加十进制数字，左侧补 0 到 width 位，零分配
func appendPad(dst []byte, v uint64, width int) []byte {
	var tmp [20]byte
	i := len(tmp)
	for {
		i--
		tmp[i] = byte('0' + v%10)
		v /= 10
		width--
		if v == 0 && width <= 0 {
			break
		}
	}
	return append(dst, tmp[i:]...)
}

func appendMessage(dst []byte, template string, fmtArgs []any) []byte {
	if len(fmtArgs) == 0 {
		return append(dst, template...)
	}

	if template != "" {
		return fmt.Appendf(dst, template, fmtArgs...)
	}

	if len(fmtArgs) == 1 {
		if str, ok := fmtArgs[0].(string); ok {
			return append(dst, str...)
		}
	}
	return fmt.Append(dst, fmtArgs...)
}

func getCallerPrefix(skip int) string {
	_, file, line, ok := runtime.Caller(skip)
	if !ok {
		file = "???"
		line = 0
	}
	_, file = path.Split(file)
	return fmt.Sprintf("[%s:%d] ", file, line)
}
