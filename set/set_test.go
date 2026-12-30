package set

import (
	"sync"
	"testing"
)

func TestClearResetsLenAndEmpty(t *testing.T) {
	s := New()
	s.Add(1)
	s.Add(2)
	s.Add(2)

	if s.Len() != 2 {
		t.Fatalf("Len = %d, want 2", s.Len())
	}

	s.Clear()
	if s.Len() != 0 {
		t.Fatalf("Clear 后 Len = %d, want 0", s.Len())
	}
	if !s.IsEmpty() {
		t.Fatal("Clear 后 IsEmpty 应为 true")
	}
	if list := s.List(); len(list) != 0 {
		t.Fatalf("Clear 后 List = %v, want empty", list)
	}

	// Clear 后继续使用，计数必须从 0 开始
	s.Add(3)
	if s.Len() != 1 || s.IsEmpty() || !s.Has(3) {
		t.Fatalf("Clear 后重新 Add 状态错误: Len=%d IsEmpty=%v Has=%v", s.Len(), s.IsEmpty(), s.Has(3))
	}
}

func TestConcurrentMutationsCountMatchesList(t *testing.T) {
	s := New()
	var wg sync.WaitGroup
	for g := 0; g < 8; g++ {
		wg.Add(1)
		go func(g int) {
			defer wg.Done()
			for i := 0; i < 2000; i++ {
				k := (g*997 + i) % 200
				switch i % 5 {
				case 0, 1:
					s.Add(k)
				case 2:
					s.Remove(k)
				case 3:
					if i%50 == 0 {
						s.Clear()
					}
				default:
					s.Has(k)
				}
			}
		}(g)
	}
	wg.Wait()

	if got, want := s.Len(), len(s.List()); got != want {
		t.Fatalf("并发操作后 Len = %d，List 长度 = %d，计数不一致", got, want)
	}
	if s.IsEmpty() != (s.Len() == 0) {
		t.Fatalf("IsEmpty 与 Len 不一致: IsEmpty=%v Len=%d", s.IsEmpty(), s.Len())
	}
}
