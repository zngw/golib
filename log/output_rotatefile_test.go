package log

import (
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"
)

func newTestWriter(t *testing.T, mode rotateFileMode) *rotateFileWriter {
	t.Helper()
	return newRotateFileWriter(rotateFileConfig{
		FileName: filepath.Join(t.TempDir(), "sub", "file.log"),
		Mode:     mode,
	})
}

// P1: 半小时时区下旧的 Truncate 算法算不到本地零点
func TestNextMidnightHalfHourZone(t *testing.T) {
	loc := time.FixedZone("IST", 5*3600+30*60)
	now := time.Date(2026, 12, 28, 13, 10, 0, 0, loc)

	got := nextMidnight(now)
	want := time.Date(2026, 12, 29, 0, 0, 0, 0, loc)
	if !got.Equal(want) {
		t.Fatalf("nextMidnight = %v, want %v", got, want)
	}
	if got.Location() != loc {
		t.Fatalf("nextMidnight lost location: %v", got.Location())
	}

	// 旧实现：Truncate 按绝对时间取整，在 +5:30 时区得到的 Hour() 永远不是 0
	if oldNext := now.Truncate(time.Hour).Add(time.Hour); oldNext.Hour() == 0 {
		t.Fatalf("expected legacy algorithm to never hit local midnight, got %v", oldNext)
	}
}

// P1: 靠近零点也不能算错（旧实现在 23:00 之后才可能碰巧正确）
func TestNextMidnightJustBeforeMidnight(t *testing.T) {
	loc := time.FixedZone("NPT", 5*3600+45*60)
	now := time.Date(2026, 12, 28, 23, 59, 59, 0, loc)

	got := nextMidnight(now)
	want := time.Date(2026, 12, 29, 0, 0, 0, 0, loc)
	if !got.Equal(want) {
		t.Fatalf("nextMidnight = %v, want %v", got, want)
	}
	if d := got.Sub(now); d != time.Second {
		t.Fatalf("nextMidnight distance = %v, want 1s", d)
	}
}

// P0: 停止后台 goroutine 必须立即返回，且不能与日切抢锁死锁
func TestCloseStopsDailyGoroutinePromptly(t *testing.T) {
	for i := 0; i < 20; i++ {
		fw := newTestWriter(t, rotateFileModeDaily)
		fw.Init()

		done := make(chan struct{})
		go func() {
			defer close(done)
			_ = fw.Close()
		}()

		select {
		case <-done:
		case <-time.After(3 * time.Second):
			t.Fatal("Close blocked: daily goroutine is not interruptible")
		}
	}
}

func TestInitCloseRepeat(t *testing.T) {
	fw := newTestWriter(t, rotateFileModeDaily)
	for i := 0; i < 5; i++ {
		fw.Init()
		if _, err := fw.Write([]byte("hello\n")); err != nil {
			t.Fatalf("write: %v", err)
		}
		if err := fw.Close(); err != nil {
			t.Fatalf("close: %v", err)
		}
	}
}

// P0: Close/Init 与并发 Rotate 不得死锁
func TestCloseWhileRotating(t *testing.T) {
	fw := newTestWriter(t, rotateFileModeDaily)
	fw.Init()

	stop := make(chan struct{})
	var wg sync.WaitGroup
	wg.Add(1)
	go func() {
		defer wg.Done()
		for {
			select {
			case <-stop:
				return
			default:
				_ = fw.Rotate()
			}
		}
	}()

	time.Sleep(20 * time.Millisecond)

	done := make(chan struct{})
	go func() {
		defer close(done)
		_ = fw.Close()
	}()

	select {
	case <-done:
	case <-time.After(5 * time.Second):
		close(stop)
		t.Fatal("Close deadlocked with concurrent Rotate")
	}

	close(stop)
	wg.Wait()

	// 并发 Rotate 可能在 Close 之后又把文件打开，测试结束前再关一次
	if err := fw.Close(); err != nil {
		t.Fatalf("close after rotate stopped: %v", err)
	}
}

// P2: 同一秒内多次轮转不能覆盖已有备份
func TestRotateDoesNotOverwriteBackup(t *testing.T) {
	fw := newTestWriter(t, rotateFileModeNone)

	if _, err := fw.Write([]byte("first\n")); err != nil {
		t.Fatalf("write: %v", err)
	}
	if err := fw.Rotate(); err != nil {
		t.Fatalf("first rotate: %v", err)
	}
	if _, err := fw.Write([]byte("second\n")); err != nil {
		t.Fatalf("write: %v", err)
	}
	if err := fw.Rotate(); err != nil {
		t.Fatalf("second rotate: %v", err)
	}
	t.Cleanup(func() { _ = fw.Close() })

	files, err := fw.oldLogFiles()
	if err != nil {
		t.Fatalf("oldLogFiles: %v", err)
	}
	if len(files) != 2 {
		t.Fatalf("want 2 backups, got %d", len(files))
	}

	contents := make(map[string]bool)
	for _, f := range files {
		data, err := os.ReadFile(filepath.Join(fw.dir(), f.info.Name()))
		if err != nil {
			t.Fatalf("read backup %s: %v", f.info.Name(), err)
		}
		contents[string(data)] = true
	}
	for _, want := range []string{"first\n", "second\n"} {
		if !contents[want] {
			t.Fatalf("backup content %q lost, git %v", want, contents)
		}
	}
}

func TestBackupNameSkipsExisting(t *testing.T) {
	dir := t.TempDir()
	fw := &rotateFileWriter{cfg: rotateFileConfig{FileName: filepath.Join(dir, "file.log")}}
	ts := time.Date(2026, 1, 2, 1, 2, 3, 0, time.Local)

	first := fw.backupName(fw.cfg.FileName, ts)
	if first != filepath.Join(dir, "file.20260102-010203.log") {
		t.Fatalf("unexpected backup name: %s", first)
	}
	if err := os.WriteFile(first, []byte("x"), 0o600); err != nil {
		t.Fatal(err)
	}

	second := fw.backupName(fw.cfg.FileName, ts)
	if second == first {
		t.Fatalf("backupName returned occupied name: %s", second)
	}
	if second != filepath.Join(dir, "file.20260102-010203-1.log") {
		t.Fatalf("unexpected backup name: %s", second)
	}
}

// 带序号后缀的备份文件仍然要能被保留策略识别
func TestParseTimeFromBackupName(t *testing.T) {
	fw := &rotateFileWriter{}
	want := time.Date(2026, 1, 2, 1, 2, 3, 0, time.Local)

	cases := []struct {
		name string
		ok   bool
	}{
		{"file.20260102-010203.log", true},
		{"file.20260102-010203-1.log", true},
		{"file.20260102-010203-12.log", true},
		{"file.log", false},
		{"other.20260102-010203.log", false},
		{"file.20260102-010203.txt", false},
		{"file.20260102-010203-x.log", false},
		{"file.20260102-010203-.log", false},
	}

	for _, c := range cases {
		got, err := fw.parseTimeFromBackupName(c.name, "file.", ".log")
		if c.ok {
			if err != nil {
				t.Fatalf("%s: unexpected error: %v", c.name, err)
			}
			if !got.Equal(want) {
				t.Fatalf("%s: got %v, want %v", c.name, got, want)
			}
			continue
		}
		if err == nil {
			t.Fatalf("%s: expected error, got %v", c.name, got)
		}
	}
}

func TestClearFilesKeepsRecentBackups(t *testing.T) {
	fw := newTestWriter(t, rotateFileModeDaily)
	fw.cfg.MaxDays = 1

	if err := os.MkdirAll(fw.dir(), 0o755); err != nil {
		t.Fatal(err)
	}
	now := time.Now()
	old := fw.backupName(fw.cfg.FileName, now.Add(-48*time.Hour))
	keep := fw.backupName(fw.cfg.FileName, now.Add(-2*time.Hour))
	for _, name := range []string{old, keep} {
		if err := os.WriteFile(name, []byte("x"), 0o600); err != nil {
			t.Fatal(err)
		}
	}

	if err := fw.clearFiles(); err != nil {
		t.Fatalf("clearFiles: %v", err)
	}
	if _, err := os.Stat(old); !os.IsNotExist(err) {
		t.Fatalf("expired backup not removed: %v", err)
	}
	if _, err := os.Stat(keep); err != nil {
		t.Fatalf("recent backup removed: %v", err)
	}
}

func TestDefaultMaxFileSize(t *testing.T) {
	if defaultMaxFileSize != 1024*1024*1024 {
		t.Fatalf("defaultMaxFileSize = %d, want 1GB", defaultMaxFileSize)
	}

	fw := newTestWriter(t, rotateFileModeNone)
	if fw.cfg.MaxSize != defaultMaxFileSize {
		t.Fatalf("MaxSize = %d, want %d", fw.cfg.MaxSize, defaultMaxFileSize)
	}

	fw = newRotateFileWriter(rotateFileConfig{FileName: "x.log", MaxSize: -1})
	if fw.cfg.MaxSize != defaultMaxFileSize {
		t.Fatalf("MaxSize(-1) = %d, want %d", fw.cfg.MaxSize, defaultMaxFileSize)
	}
}

// 达到大小上限后切新文件，且不丢任何一条日志
func TestRotateBySize(t *testing.T) {
	fw := newTestWriter(t, rotateFileModeNone)
	fw.cfg.MaxSize = 10

	const rec = "abcd"
	const count = 9
	for i := 0; i < count; i++ {
		if _, err := fw.Write([]byte(rec)); err != nil {
			t.Fatalf("write %d: %v", i, err)
		}
	}
	if err := fw.Close(); err != nil {
		t.Fatalf("close: %v", err)
	}

	entries, err := os.ReadDir(fw.dir())
	if err != nil {
		t.Fatal(err)
	}
	if len(entries) < 2 {
		t.Fatalf("expect rotated files, got %d file(s)", len(entries))
	}

	var total int
	for _, entry := range entries {
		data, err := os.ReadFile(filepath.Join(fw.dir(), entry.Name()))
		if err != nil {
			t.Fatalf("read %s: %v", entry.Name(), err)
		}
		// 允许最后一个文件超过上限一条记录
		if limit := fw.cfg.MaxSize + int64(len(rec)); int64(len(data)) > limit {
			t.Fatalf("%s size %d exceeds %d", entry.Name(), len(data), limit)
		}
		total += len(data) / len(rec)
	}
	if total != count {
		t.Fatalf("want %d records in total, got %d", count, total)
	}
}

// 单条日志本身超过上限时不能死循环，必须照常写入
func TestRotateBySizeOversizeRecord(t *testing.T) {
	fw := newTestWriter(t, rotateFileModeNone)
	fw.cfg.MaxSize = 10

	big := make([]byte, 100)
	n, err := fw.Write(big)
	if err != nil || n != len(big) {
		t.Fatalf("write big record: n=%d err=%v", n, err)
	}
	if _, err := fw.Write([]byte("next\n")); err != nil {
		t.Fatalf("write next: %v", err)
	}
	if err := fw.Close(); err != nil {
		t.Fatalf("close: %v", err)
	}

	backups, err := fw.oldLogFiles()
	if err != nil {
		t.Fatal(err)
	}
	if len(backups) != 1 {
		t.Fatalf("want 1 backup, got %d", len(backups))
	}
	data, err := os.ReadFile(filepath.Join(fw.dir(), backups[0].info.Name()))
	if err != nil {
		t.Fatal(err)
	}
	if len(data) != len(big) {
		t.Fatalf("backup size = %d, want %d", len(data), len(big))
	}

	cur, err := os.ReadFile(fw.cfg.FileName)
	if err != nil {
		t.Fatal(err)
	}
	if string(cur) != "next\n" {
		t.Fatalf("current file = %q, want %q", cur, "next\n")
	}
}

// 进程重启后要用磁盘上的真实大小判断是否切分
func TestRotateBySizeUsesExistingFileSize(t *testing.T) {
	fw := newTestWriter(t, rotateFileModeNone)
	fw.cfg.MaxSize = 10

	if err := os.MkdirAll(fw.dir(), 0o755); err != nil {
		t.Fatal(err)
	}
	old := strings.Repeat("x", 100)
	if err := os.WriteFile(fw.cfg.FileName, []byte(old), 0o600); err != nil {
		t.Fatal(err)
	}

	if _, err := fw.Write([]byte("new\n")); err != nil {
		t.Fatalf("write: %v", err)
	}
	if err := fw.Close(); err != nil {
		t.Fatalf("close: %v", err)
	}

	backups, err := fw.oldLogFiles()
	if err != nil {
		t.Fatal(err)
	}
	if len(backups) != 1 {
		t.Fatalf("want 1 backup, got %d", len(backups))
	}
	data, err := os.ReadFile(filepath.Join(fw.dir(), backups[0].info.Name()))
	if err != nil {
		t.Fatal(err)
	}
	if string(data) != old {
		t.Fatalf("backup content mismatch: %d bytes", len(data))
	}

	cur, err := os.ReadFile(fw.cfg.FileName)
	if err != nil {
		t.Fatal(err)
	}
	if string(cur) != "new\n" {
		t.Fatalf("current file = %q, want %q", cur, "new\n")
	}
}
