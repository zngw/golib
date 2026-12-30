package log

import (
	"fmt"
	"path/filepath"
	"sync"
	"testing"
	"time"
)

// 并发写日志的同时热更新配置（WithOptions）不能产生数据竞争/崩溃
func TestConcurrentWithOptionsAndLogging(t *testing.T) {
	dir := t.TempDir()
	l := New(Option{LogPath: "console"})

	stop := make(chan struct{})
	var wg sync.WaitGroup
	for g := 0; g < 4; g++ {
		wg.Add(1)
		go func(g int) {
			defer wg.Done()
			for i := 0; ; i++ {
				select {
				case <-stop:
					return
				default:
				}
				l.Info("g=%d i=%d", g, i)
				l.Debug("net", "debug %d", i)
				time.Sleep(100 * time.Microsecond)
			}
		}(g)
	}

	for i := 0; i < 20; i++ {
		switch i % 3 {
		case 0:
			l.WithOptions(Option{
				LogPath:  filepath.Join(dir, fmt.Sprintf("a-%d.log", i%2)),
				LogLevel: "trace",
				Tags:     "net",
			})
		case 1:
			l.WithOptions(Option{
				LogPath:       filepath.Join(dir, fmt.Sprintf("b-%d.log", i%2)),
				LogLevel:      "debug",
				DisableCaller: true,
				CallerSkip:    1,
			})
		default:
			l.WithOptions(Option{
				LogPath:  "console",
				LogLevel: "info",
			})
		}
	}

	close(stop)
	wg.Wait()
	// 关闭最后一次打开的文件 writer（切换到 console 会 CloseLog 旧 writer）
	l.WithOptions(Option{LogPath: "console"})
}
