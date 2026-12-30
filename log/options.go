package log

// Option 日志配置
type Option struct {
	LogPath         string      // 日志输入文件， console为终端输出
	LogLevel        string      // 日志等级
	Tags            string      // 日志Tag
	MaxDays         int         // 日志文件保留日期（仅在指定 LogPath 重建 writer 时生效）
	MaxFileSize     int64       // 单个日志文件大小上限（字节），<=0 使用默认 1GB，达到后切新文件（仅在指定 LogPath 重建 writer 时生效）
	DisableLogColor bool        // 终端输出是否显示颜色
	DisableCaller   bool        // 是否打印调用文件
	CallerSkip      int         // 打印文件级
	OnError         func(error) // 写入或关闭日志失败时的回调，可为 nil
}
