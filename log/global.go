package log

var logger = New(Option{
	DisableLogColor: false,
	CallerSkip:      1,
})

func Init(opt Option) {
	logger.WithOptions(opt)
}

// Close 关闭全局日志对象（停止文件轮转 goroutine 并关闭文件）
func Close() error {
	return logger.Close()
}

func Error(format string, v ...any) {
	logger.Error(format, v...)
}

func Warn(format string, v ...any) {
	logger.Warn(format, v...)
}

func Info(format string, v ...any) {
	logger.Info(format, v...)
}

func Debug(format string, v ...any) {
	logger.Debug(format, v...)
}

func Trace(format string, v ...any) {
	logger.Trace(format, v...)
}

func Log(level Level, offset int, msg string, args ...any) {
	logger.Log(level, offset, msg, args...)
}
