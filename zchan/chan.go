// Package zchan
// @Description 无限缓存channel
// @Author  55
// @Date  2022/5/30
package zchan

import (
	"fmt"
	"sync"

	"github.com/zngw/golib/ringbuffer"
)

type ZChan[T any] struct {
	In     chan<- T                  // 写入channel
	Out    <-chan T                  // 读取channel
	in     chan T                    // 内部可关闭的写入channel（与 In 指向同一 channel）
	buffer *ringbuffer.RingBuffer[T] // 双向环形链表

	closeOnce sync.Once
	done      chan struct{} // process 结束且 Out 关闭后关闭
}

// Len 返回当前约略的元素总数。
// 注意：元素会在 In、内部 goroutine、buffer、Out 之间流转，
// 并发传输的瞬间可能短暂多计（已进入 Out 但尚未从 buffer Pop）或漏计，因此不是精确快照。
func (uc *ZChan[T]) Len() int {
	return len(uc.In) + uc.BufLen() + len(uc.Out)
}

// BufLen uc的buf中的元素数量
func (uc *ZChan[T]) BufLen() int {
	return uc.buffer.Len()
}

// New 新建一个无限缓存的Channel，并指定In和Out大小(In和Out设置得一样大)
func New[T any](initCapacity int) (ch *ZChan[T], err error) {
	if initCapacity <= 0 {
		return nil, fmt.Errorf("initCapacity 必须大于 0")
	}

	rb, err := ringbuffer.NewRingBuffer[T](512)
	if err != nil {
		return
	}

	in := make(chan T, initCapacity)
	out := make(chan T, initCapacity)
	ch = &ZChan[T]{In: in, Out: out, in: in, buffer: rb, done: make(chan struct{})}

	go process(in, out, ch)

	return
}

// Close 关闭写入端 In，之后 process 会把剩余数据全部发送到 Out 再关闭 Out。
// 可重复调用；若已通过 close(zc.In) 关闭过也不会 panic。
// 注意：Close 不会等待剩余数据被消费，需要等待请配合 Wait，并确保消费者持续读取 Out。
func (zc *ZChan[T]) Close() {
	zc.closeOnce.Do(func() {
		if zc.in == nil {
			return
		}
		// 用户可能已直接 close(zc.In)，这里忽略重复关闭的 panic
		defer func() { _ = recover() }()
		close(zc.in)
	})
}

// Wait 阻塞等待内部 goroutine 处理完所有数据并关闭 Out
func (zc *ZChan[T]) Wait() {
	if zc.done != nil {
		<-zc.done
	}
}

// 内部Worker Goroutine实现
func process[T any](in <-chan T, out chan<- T, ch *ZChan[T]) {
	defer func() {
		close(out)
		close(ch.done)
	}()

	// inCh 在 in 关闭后置为 nil，select 会因此禁用该分支，
	// 后续只把 buffer 中的数据按 FIFO 全部发送给 out，发完再关闭 out
	inCh := in
	for {
		if ch.buffer.Len() == 0 {
			if inCh == nil {
				return
			}
			value, ok := <-inCh
			if !ok {
				return
			}
			// out 有空位直接发送，否则进入 buffer
			select {
			case out <- value:
			default:
				ch.buffer.Write(value)
			}
			continue
		}

		// buffer 非空时同时等待新输入和输出机会，避免忙等，
		// 且新输入总是追加到 buffer 尾部、输出总取 buffer 头部，保证 FIFO
		val, ok := ch.buffer.Peek()
		if !ok {
			continue
		}
		select {
		case v, okIn := <-inCh:
			if !okIn {
				inCh = nil
				continue
			}
			ch.buffer.Write(v)
		case out <- val:
			ch.buffer.Pop()
			if ch.buffer.IsEmpty() {
				ch.buffer.Reset()
			}
		}
	}
}
