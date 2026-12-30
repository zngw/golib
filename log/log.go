package log

import (
	"fmt"
	"io"
	"path"
	"runtime"
	"strings"
	"sync"
	"sync/atomic"
	"time"
)

type writer interface {
	WriteLog([]byte, Level) (n int, err error)
	CloseLog() error
}

type Logger struct {
	// mu 保护配置字段的读写：日志写入路径持读锁，WithOptions/Init 持写锁。
	// 写锁期间不会存在进行中的日志写入，可安全替换并关闭旧 writer。
	mu sync.RWMutex

	outMu sync.Mutex
	out   io.Writer

	level         Level
	tags          tags
	colorful      bool
	callerEnabled bool
	callerSkip    int
	closed        bool
	onError       func(error)
}

// New 新建日志对象， 使用`opt ...`的目的是为了让New可以缺省参数使用，实际只使用到了opt[0]
func New(opt ...Option) *Logger {
	l := &Logger{}
	if len(opt) > 0 {
		l.WithOptions(opt[0])
	} else {
		l.WithOptions(Option{})
	}
	return l
}

// WithOptions 修改当前的日志配置。
// 注意：LogLevel 非法时会被静默忽略；需要校验请使用 UpdateOptions 或 ValidateOption。
// MaxDays/MaxFileSize 仅在本次指定了非空 LogPath（或首次初始化）时随 writer 重建生效。
func (l *Logger) WithOptions(opt Option) {
	var closeErr error
	var onError func(error)

	func() {
		l.mu.Lock()
		defer l.mu.Unlock()

		if l.out == nil || opt.LogPath != "" {
			if l.out != nil {
				if lw, ok := l.out.(writer); ok {
					if err := lw.CloseLog(); err != nil {
						closeErr = err
					}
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
		if l.level == 0 {
			l.level = LevelTrace
		}

		l.tags = parseTags(opt.Tags)
		l.callerEnabled = !opt.DisableCaller
		if opt.CallerSkip > 0 {
			l.callerSkip = opt.CallerSkip
		}
		if opt.OnError != nil {
			l.onError = opt.OnError
		}
		l.closed = false
		onError = l.onError
	}()

	// 回调在锁外执行，避免回调重新调用 Logger 方法时死锁
	if closeErr != nil && onError != nil {
		onError(closeErr)
	}
}

// ValidateOption 校验日志配置是否合法
func ValidateOption(opt Option) error {
	if opt.LogLevel != "" {
		if _, err := parseLevel(opt.LogLevel); err != nil {
			return fmt.Errorf("invalid LogLevel %q: %w", opt.LogLevel, err)
		}
	}
	if opt.MaxDays < 0 {
		return fmt.Errorf("MaxDays must be >= 0")
	}
	return nil
}

// UpdateOptions 校验并更新日志配置，配置非法时返回错误且不修改现有配置
func (l *Logger) UpdateOptions(opt Option) error {
	if err := ValidateOption(opt); err != nil {
		return err
	}
	l.WithOptions(opt)
	return nil
}

// Close 关闭日志对象并停止后台轮转 goroutine，可重复调用。
// Close 后再写日志会被忽略；再次调用 WithOptions/Init 可重新启用。
func (l *Logger) Close() error {
	l.mu.Lock()
	defer l.mu.Unlock()

	if l.closed {
		return nil
	}
	l.closed = true
	if l.out == nil {
		return nil
	}
	if lw, ok := l.out.(writer); ok {
		return lw.CloseLog()
	}
	return nil
}

func (l *Logger) log(level Level, offset int, msg string, args ...any) {
	werr, onError := l.writeLog(level, offset, msg, args...)
	if werr != nil && onError != nil {
		onError(werr)
	}
}

func (l *Logger) writeLog(level Level, offset int, msg string, args ...any) (werr error, onError func(error)) {
	l.mu.RLock()
	defer l.mu.RUnlock()

	if l.closed {
		return nil, nil
	}

	show := l.level.Enabled(level)
	if !show {
		return nil, nil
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
		return nil, nil
	}

	caller := ""
	if l.callerEnabled {
		// 4 = getCallerPrefix + writeLog + log + 公开日志方法(Error/Info/...)
		caller = getCallerPrefix(4 + l.callerSkip + offset)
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
		_, werr = lw.WriteLog(buf, level)
	} else {
		l.outMu.Lock()
		_, werr = l.out.Write(buf)
		l.outMu.Unlock()
	}

	*bufp = buf[:0]
	lineBufPool.Put(bufp)
	return werr, l.onError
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
