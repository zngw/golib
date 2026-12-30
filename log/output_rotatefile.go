package log

import (
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"sync"
	"time"
)

var defaultLogFileName = "file.log"

// 单个日志文件默认大小上限：1GB，达到后切新文件
const defaultMaxFileSize int64 = 1024 * 1024 * 1024

type rotateFileMode string

const (
	rotateFileModeNone  rotateFileMode = ""
	rotateFileModeDaily rotateFileMode = "daily"
)

var _ io.WriteCloser = (*rotateFileWriter)(nil)

type rotateFileConfig struct {
	FileName string
	Mode     rotateFileMode
	MaxDays  int
	MaxSize  int64 // 单文件大小上限（字节），<=0 使用 defaultMaxFileSize
}

type rotateFileWriter struct {
	cfg rotateFileConfig

	// mu 保护 file 与当前文件大小，写日志主路径与轮转都会用到
	mu          sync.Mutex
	file        *os.File
	size        int64
	lastCleanup time.Time // 上次清理过期备份的时间，避免每次按大小切分都扫描目录

	// stopMu 只保护 stopCh 与后台 goroutine 的启停，不能与 mu 嵌套使用：
	// 后台 goroutine 在轮转时会去抢 mu，若 stop 路径持有 mu 再 wg.Wait 就会死锁
	stopMu sync.Mutex
	stopCh chan struct{}
	wg     sync.WaitGroup
}

func newRotateFileWriter(cfg rotateFileConfig) *rotateFileWriter {
	if cfg.FileName == "" {
		cfg.FileName = defaultLogFileName
	}
	if cfg.MaxSize <= 0 {
		cfg.MaxSize = defaultMaxFileSize
	}
	fw := &rotateFileWriter{
		cfg: cfg,
	}
	return fw
}

// stopDailyGoroutine 停止后台日切 goroutine，调用前不得持有 fw.mu
func (fw *rotateFileWriter) stopDailyGoroutine() {
	fw.stopMu.Lock()
	defer fw.stopMu.Unlock()

	if fw.stopCh == nil {
		return
	}
	close(fw.stopCh)
	fw.stopCh = nil
	fw.wg.Wait()
}

func (fw *rotateFileWriter) Init() {
	fw.stopDailyGoroutine()

	if fw.cfg.Mode != rotateFileModeDaily {
		return
	}

	fw.stopMu.Lock()
	stopCh := make(chan struct{})
	fw.stopCh = stopCh
	fw.wg.Add(1)
	fw.stopMu.Unlock()

	go func() {
		defer fw.wg.Done()
		fw.dailyRotate(stopCh)
	}()
}

func (fw *rotateFileWriter) Write(p []byte) (n int, err error) {
	return fw.WriteLog(p, LevelInfo)
}

func (fw *rotateFileWriter) WriteLog(p []byte, _ Level) (int, error) {
	fw.mu.Lock()
	defer fw.mu.Unlock()

	if fw.file == nil {
		if err := fw.openExistingOrNew(); err != nil {
			return 0, err
		}
	}

	// 已达大小上限：先切新文件再写。续写的旧文件可能本来就超限，
	// 所以必须在打开之后再判断一次。切分失败时继续写旧文件，宁可变大也不丢日志
	if fw.size >= fw.cfg.MaxSize {
		if err := fw.rotate(); err != nil && fw.file == nil {
			if err := fw.openExistingOrNew(); err != nil {
				return 0, err
			}
		}
	}

	n, err := fw.file.Write(p)
	fw.size += int64(n)
	return n, err
}

func (fw *rotateFileWriter) CloseLog() error {
	return fw.Close()
}

func (fw *rotateFileWriter) Rotate() error {
	fw.mu.Lock()
	defer fw.mu.Unlock()
	return fw.rotate()
}

func (fw *rotateFileWriter) rotate() error {
	if err := fw.closeFile(); err != nil {
		return err
	}
	if err := fw.openNew(); err != nil {
		return err
	}
	// 过期备份清理按小时节流，避免频繁按大小切分时反复扫描目录
	if fw.cfg.Mode == rotateFileModeDaily && fw.cfg.MaxDays > 0 {
		now := time.Now()
		if fw.lastCleanup.IsZero() || now.Sub(fw.lastCleanup) >= time.Hour {
			_ = fw.clearFiles()
			fw.lastCleanup = now
		}
	}
	return nil
}

func (fw *rotateFileWriter) openExistingOrNew() error {
	info, err := os.Stat(fw.cfg.FileName)
	if os.IsNotExist(err) {
		return fw.openNew()
	}
	if err != nil {
		return fmt.Errorf("get stat of logfile error: %s", err)
	}

	file, err := os.OpenFile(fw.cfg.FileName, os.O_APPEND|os.O_WRONLY, 0o644)
	if err != nil {
		return fw.openNew()
	}
	fw.file = file
	// 续写已有文件时要用磁盘上的真实大小判断是否该切分
	fw.size = info.Size()
	return nil
}

func (fw *rotateFileWriter) openNew() error {
	err := os.MkdirAll(fw.dir(), 0o755)
	if err != nil {
		return fmt.Errorf("mkdir directories [%s] for new logfile error: %s", fw.dir(), err)
	}

	mode := os.FileMode(0o600)
	info, err := os.Stat(fw.cfg.FileName)
	switch {
	case err == nil:
		mode = info.Mode()
		newName := fw.backupName(fw.cfg.FileName, time.Now())
		if err := os.Rename(fw.cfg.FileName, newName); err != nil {
			return fmt.Errorf("rename logfile error: %s", err)
		}
	case os.IsNotExist(err):
	default:
		// 不要继续往下走：OpenFile 带 O_TRUNC 会把无法 stat 的旧文件截断
		return fmt.Errorf("get stat of logfile error: %s", err)
	}

	f, err := os.OpenFile(fw.cfg.FileName, os.O_CREATE|os.O_WRONLY|os.O_TRUNC, mode)
	if err != nil {
		return fmt.Errorf("open new logfile error: %s", err)
	}
	fw.file = f
	fw.size = 0
	return nil
}

var backupTimeFormat = "20060102-150405"

// backupTimeLen 是时间戳固定长度（布局里都是定长字段）
const backupTimeLen = len("20060102-150405")

// backupName 生成备份文件名。同一秒内可能多次轮转，此时追加 -1、-2 … 序号，
// 避免 os.Rename 覆盖上一个备份导致日志丢失
func (fw *rotateFileWriter) backupName(name string, t time.Time) string {
	dir := filepath.Dir(name)
	filename := filepath.Base(name)
	ext := filepath.Ext(filename)
	prefix := filename[:len(filename)-len(ext)]

	timestamp := t.Format(backupTimeFormat)
	candidate := filepath.Join(dir, fmt.Sprintf("%s.%s%s", prefix, timestamp, ext))
	for i := 1; i <= 10000; i++ {
		if _, err := os.Lstat(candidate); os.IsNotExist(err) {
			return candidate
		}
		candidate = filepath.Join(dir, fmt.Sprintf("%s.%s-%d%s", prefix, timestamp, i, ext))
	}
	// 极端情况下同一秒超过 10000 次轮转，继续用纳秒时间戳生成未占用文件名
	suffix := time.Now().UnixNano()
	for {
		candidate = filepath.Join(dir, fmt.Sprintf("%s.%s-%d%s", prefix, timestamp, suffix, ext))
		if _, err := os.Lstat(candidate); os.IsNotExist(err) {
			return candidate
		}
		suffix++
	}
}

func (fw *rotateFileWriter) parseTimeFromBackupName(filename, prefix, ext string) (time.Time, error) {
	if !strings.HasPrefix(filename, prefix) {
		return time.Time{}, errors.New("missmatched prefix")
	}
	if !strings.HasSuffix(filename, ext) {
		return time.Time{}, errors.New("missmatched ext")
	}

	if len(filename) <= len(prefix)+len(ext) {
		return time.Time{}, errors.New("missmatched prefix and ext")
	}

	base := filename[len(prefix) : len(filename)-len(ext)]
	if len(base) < backupTimeLen {
		return time.Time{}, errors.New("missmatched prefix and ext")
	}

	t, err := time.ParseInLocation(backupTimeFormat, base[:backupTimeLen], time.Local)
	if err != nil {
		return time.Time{}, err
	}

	// 容忍同秒冲突时追加的 -N 序号
	if rest := base[backupTimeLen:]; rest != "" {
		if !strings.HasPrefix(rest, "-") {
			return time.Time{}, errors.New("missmatched backup name suffix")
		}
		if _, err := strconv.Atoi(rest[1:]); err != nil {
			return time.Time{}, errors.New("missmatched backup name suffix")
		}
	}
	return t, nil
}

func (fw *rotateFileWriter) dir() string {
	return filepath.Dir(fw.cfg.FileName)
}

// nextMidnight 返回 now 之后的第一个本地零点。
// 不能用 now.Truncate(time.Hour) + time.Hour：Truncate 按绝对时间取整，
// 在 +5:30、+5:45 这类时区永远不会落在本地整点，日切会失效。
func nextMidnight(now time.Time) time.Time {
	y, m, d := now.Date()
	return time.Date(y, m, d+1, 0, 0, 0, 0, now.Location())
}

// sleepUntil 等待到 t；收到停止信号返回 false
func sleepUntil(stopCh <-chan struct{}, t time.Time) bool {
	if d := time.Until(t); d > 0 {
		timer := time.NewTimer(d)
		defer timer.Stop()
		select {
		case <-timer.C:
		case <-stopCh:
			return false
		}
	}
	return true
}

func (fw *rotateFileWriter) dailyRotate(stopCh <-chan struct{}) {
	for {
		if !sleepUntil(stopCh, nextMidnight(time.Now())) {
			return
		}
		if !fw.rotateWithRetry(stopCh) {
			return
		}
	}
}

// rotateWithRetry 轮转失败时每分钟持续重试直到成功或收到停止信号；返回 false 表示收到停止信号
func (fw *rotateFileWriter) rotateWithRetry(stopCh <-chan struct{}) bool {
	for {
		if err := fw.Rotate(); err == nil {
			return true
		}
		if !sleepUntil(stopCh, time.Now().Add(time.Minute)) {
			return false
		}
	}
}

type logFileInfo struct {
	info os.FileInfo
	t    time.Time
}

func (fw *rotateFileWriter) oldLogFiles() ([]logFileInfo, error) {
	entries, err := os.ReadDir(fw.dir())
	if err != nil {
		return nil, fmt.Errorf("read log file directory error: %s", err)
	}
	fileInfos := make([]logFileInfo, 0)

	filename := filepath.Base(fw.cfg.FileName)
	ext := filepath.Ext(filename)
	prefix := filename[:len(filename)-len(ext)] + "."

	for _, entry := range entries {
		if entry.IsDir() {
			continue
		}
		info, err := entry.Info()
		if err != nil {
			continue
		}

		if t, err := fw.parseTimeFromBackupName(entry.Name(), prefix, ext); err == nil {
			fileInfos = append(fileInfos, logFileInfo{info: info, t: t})
			continue
		}
	}

	slices.SortFunc(fileInfos, func(a, b logFileInfo) int {
		return a.t.Compare(b.t)
	})
	return fileInfos, nil
}

func (fw *rotateFileWriter) clearFiles() error {
	if fw.cfg.Mode == rotateFileModeNone {
		return nil
	}
	if fw.cfg.Mode == rotateFileModeDaily && fw.cfg.MaxDays <= 0 {
		return nil
	}

	files, err := fw.oldLogFiles()
	if err != nil {
		return err
	}

	var toRemove []logFileInfo
	if fw.cfg.Mode == rotateFileModeDaily {
		cutoff := time.Now().Add(-time.Duration(fw.cfg.MaxDays) * time.Duration(24) * time.Hour).Add(5 * time.Millisecond)
		for _, f := range files {
			if f.t.Before(cutoff) {
				toRemove = append(toRemove, f)
			}
		}
	}

	for _, f := range toRemove {
		_ = os.Remove(filepath.Join(fw.dir(), f.info.Name()))
	}
	return nil
}

func (fw *rotateFileWriter) Close() error {
	// 先停 goroutine（不持 mu），否则可能与零点轮转抢锁死锁
	fw.stopDailyGoroutine()

	fw.mu.Lock()
	defer fw.mu.Unlock()
	return fw.closeFile()
}

func (fw *rotateFileWriter) closeFile() error {
	if fw.file == nil {
		return nil
	}
	err := fw.file.Close()
	fw.file = nil
	return err
}
