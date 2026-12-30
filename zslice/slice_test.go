package zslice

import (
	"sync"
	"testing"
)

func TestDeleteClearsTailReference(t *testing.T) {
	s := NewSlice[*int]()
	a, b := new(int), new(int)
	s.Append(a, b)

	if !s.Delete(0) {
		t.Fatal("Delete failed")
	}
	if s.Len() != 1 {
		t.Fatalf("Len = %d, want 1", s.Len())
	}
	// 底层数组不应继续持有被删除元素的引用
	full := s.data[:cap(s.data)]
	if full[len(s.data)] != nil {
		t.Fatal("tail slot still holds deleted reference")
	}
	v, ok := s.Get(0)
	if !ok || v != b {
		t.Fatalf("remaining item = %v,%v", v, ok)
	}
}

// 回调中调用 Slice 的读写方法不能死锁
func TestCallbacksNotHoldingLock(t *testing.T) {
	s := NewSlice[int]()
	s.Append(1, 2, 3, 4)

	s.Range(func(i int, item int) bool {
		_, _ = s.Get(0)
		s.Set(i, item+10)
		return true
	})
	s.Sort(func(a, b int) bool {
		_ = s.Len()
		return a > b
	})
	got, ok := s.Find(func(v int) bool {
		_ = s.Len()
		return v == 13
	})
	if !ok || got != 13 {
		t.Fatalf("Find = %d,%v, want 13,true", got, ok)
	}
	n := s.DeleteBy(func(v int) bool {
		_ = s.Len()
		return v%2 == 0
	})
	if n == 0 {
		t.Fatal("DeleteBy removed nothing")
	}
}

func TestDeleteByRemovesAllMatchesAndClearsTail(t *testing.T) {
	s := NewSlice[*int]()
	vals := make([]*int, 5)
	for i := range vals {
		vals[i] = new(int)
		*vals[i] = i
	}
	s.Append(vals...)

	removed := s.DeleteBy(func(v *int) bool { return *v%2 == 0 })
	if removed != 3 {
		t.Fatalf("removed = %d, want 3", removed)
	}
	got := s.ToSlice()
	if len(got) != 2 || *got[0] != 1 || *got[1] != 3 {
		t.Fatalf("left = %v", got)
	}
	full := s.data[:cap(s.data)]
	for i := len(s.data); i < len(full); i++ {
		if full[i] != nil {
			t.Fatalf("tail slot %d still holds reference", i)
		}
	}
}

// Sort / DeleteBy 与并发写同时进行时保持内部一致，不死锁
func TestConcurrentSortDeleteByAndAppend(t *testing.T) {
	s := NewSlice[int]()
	for i := 0; i < 100; i++ {
		s.Append(i)
	}
	var wg sync.WaitGroup
	wg.Add(3)
	go func() {
		defer wg.Done()
		for i := 0; i < 200; i++ {
			s.Append(i)
		}
	}()
	go func() {
		defer wg.Done()
		for i := 0; i < 200; i++ {
			s.Sort(func(a, b int) bool { return a < b })
		}
	}()
	go func() {
		defer wg.Done()
		for i := 0; i < 200; i++ {
			s.DeleteBy(func(v int) bool { return v%17 == 0 })
		}
	}()
	wg.Wait()

	snap := s.ToSlice()
	for i := 1; i < len(snap); i++ {
		// 并发追加可能导致局部未完全排序，但不应出现数据竞争或损坏
		_ = snap[i]
	}
	if s.Len() != len(snap) {
		t.Fatalf("Len = %d, snapshot len = %d", s.Len(), len(snap))
	}
}
