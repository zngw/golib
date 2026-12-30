package zchan

import (
	"testing"
	"time"
)

func collectWithTimeout(t *testing.T, zc *ZChan[int], timeout time.Duration) []int {
	t.Helper()
	var got []int
	deadline := time.After(timeout)
	for {
		select {
		case v, ok := <-zc.Out:
			if !ok {
				return got
			}
			got = append(got, v)
		case <-deadline:
			t.Fatal("等待 Out 数据超时")
		}
	}
}

// 关闭 In 后必须把缓冲区中的元素全部按顺序交给 Out，再关闭 Out
func TestCloseDrainsAllBufferedItems(t *testing.T) {
	zc, err := New[int](4)
	if err != nil {
		t.Fatal(err)
	}

	const n = 1000
	for i := 0; i < n; i++ {
		zc.In <- i
	}
	close(zc.In)

	got := collectWithTimeout(t, zc, 5*time.Second)
	if len(got) != n {
		t.Fatalf("收到 %d 条数据，期望 %d 条", len(got), n)
	}
	for i, v := range got {
		if v != i {
			t.Fatalf("第 %d 条数据为 %d，期望 %d（顺序/丢数据）", i, v, i)
		}
	}
	if zc.BufLen() != 0 {
		t.Fatalf("完成后 buffer 长度应为 0，实际 %d", zc.BufLen())
	}
}

// 空 channel 关闭 In 后 Out 必须被关闭
func TestCloseEmptyChannel(t *testing.T) {
	zc, err := New[int](4)
	if err != nil {
		t.Fatal(err)
	}
	close(zc.In)

	got := collectWithTimeout(t, zc, 2*time.Second)
	if len(got) != 0 {
		t.Fatalf("期望收到 0 条，实际 %d 条", len(got))
	}
}

func TestCloseAndWait(t *testing.T) {
	zc, err := New[int](4)
	if err != nil {
		t.Fatal(err)
	}
	const n = 500
	go func() {
		for i := 0; i < n; i++ {
			zc.In <- i
		}
		zc.Close()
		zc.Close() // 重复关闭不应 panic
	}()

	var got []int
	for v := range zc.Out {
		got = append(got, v)
	}

	done := make(chan struct{})
	go func() {
		zc.Wait()
		close(done)
	}()
	select {
	case <-done:
	case <-time.After(2 * time.Second):
		t.Fatal("Wait 未在 Out 关闭后返回")
	}
	if len(got) != n {
		t.Fatalf("收到 %d 条，期望 %d 条", len(got), n)
	}
	for i, v := range got {
		if v != i {
			t.Fatalf("第 %d 条为 %d", i, v)
		}
	}
}

// 外部直接 close(zc.In) 后再调用 Close 不应 panic
func TestCloseAfterExternalClose(t *testing.T) {
	zc, err := New[int](2)
	if err != nil {
		t.Fatal(err)
	}
	close(zc.In)
	zc.Close()
	zc.Wait()
}

// 生产消费并发时不能忙等、不能丢数据、不能乱序
func TestConcurrentProduceConsume(t *testing.T) {
	zc, err := New[int](4)
	if err != nil {
		t.Fatal(err)
	}

	const n = 5000
	go func() {
		for i := 0; i < n; i++ {
			zc.In <- i
		}
		close(zc.In)
	}()

	got := collectWithTimeout(t, zc, 5*time.Second)
	if len(got) != n {
		t.Fatalf("收到 %d 条数据，期望 %d 条", len(got), n)
	}
	for i, v := range got {
		if v != i {
			t.Fatalf("第 %d 条数据为 %d，期望 %d", i, v, i)
		}
	}
}
