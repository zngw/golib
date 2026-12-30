package zmap

import (
	"sync"
	"testing"
)

type user struct {
	Name string
}

func TestZeroValueMapUsable(t *testing.T) {
	var m ZMap[string, int]
	if m.Len() != 0 {
		t.Fatal("zero value Len != 0")
	}
	if _, ok := m.Load("x"); ok {
		t.Fatal("zero value should be empty")
	}
	m.Store("x", 1)
	if v, ok := m.Load("x"); !ok || v != 1 {
		t.Fatalf("Load = %v,%v", v, ok)
	}
	if v, loaded := m.LoadOrStore("y", 2); loaded || v != 2 {
		t.Fatalf("LoadOrStore = %v,%v", v, loaded)
	}
	m.Delete("x")
	if m.Len() != 1 {
		t.Fatalf("Len = %d", m.Len())
	}
	m.Clean()
	if m.Len() != 0 {
		t.Fatalf("Len after Clean = %d", m.Len())
	}
}

// CAS 对指针比较地址（与 sync.Map 一致），不是 DeepEqual 比较指针内容
func TestCompareAndSwapPointerIdentity(t *testing.T) {
	m := New[string, *user]()
	u1 := &user{Name: "same"}
	u2 := &user{Name: "same"} // 内容相同但地址不同
	m.Store("k", u1)

	if m.CompareAndSwap("k", u2, &user{Name: "new"}) {
		t.Fatal("CAS 不应因指针内容相同而成功")
	}
	if m.CompareAndDelete("k", u2) {
		t.Fatal("CompareAndDelete 不应因指针内容相同而成功")
	}
	if !m.CompareAndSwap("k", u1, &user{Name: "new"}) {
		t.Fatal("CAS with same pointer should succeed")
	}
	if v, _ := m.Load("k"); v.Name != "new" {
		t.Fatalf("value after CAS = %v", v)
	}
}

// 不可比较类型仍支持 DeepEqual 比较
func TestCompareAndSwapUncomparable(t *testing.T) {
	m := New[string, []int]()
	m.Store("k", []int{1, 2})
	if !m.CompareAndSwap("k", []int{1, 2}, []int{3, 4}) {
		t.Fatal("slice DeepEqual CAS should succeed")
	}
	if !m.CompareAndDelete("k", []int{3, 4}) {
		t.Fatal("slice DeepEqual CompareAndDelete should succeed")
	}
	if m.Len() != 0 {
		t.Fatal("key should be deleted")
	}
}

// 结构体字段里含不可比较的动态值（如 any 中放 slice）时不能 panic
func TestCompareAndSwapStructWithUncomparableInterface(t *testing.T) {
	type box struct {
		V any
	}
	m := New[string, box]()
	m.Store("k", box{V: []int{1, 2}})
	if m.CompareAndSwap("k", box{V: []int{1}}, box{V: []int{9}}) {
		t.Fatal("unequal box should not swap")
	}
	if !m.CompareAndSwap("k", box{V: []int{1, 2}}, box{V: []int{3, 4}}) {
		t.Fatal("DeepEqual box CAS should succeed")
	}
	if !m.CompareAndDelete("k", box{V: []int{3, 4}}) {
		t.Fatal("DeepEqual box CompareAndDelete should succeed")
	}
}

// Range 回调中可安全调用 ZMap 写方法，不会死锁
func TestRangeCallbackCanMutate(t *testing.T) {
	m := New[string, int]()
	m.Store("a", 1)
	m.Store("b", 2)

	m.Range(func(k string, v int) bool {
		m.Store(k+"-copy", v)
		return true
	})
	if m.Len() != 4 {
		t.Fatalf("Len = %d, want 4", m.Len())
	}
}

func TestConcurrentAccess(t *testing.T) {
	m := New[int, int]()
	var wg sync.WaitGroup
	for g := 0; g < 8; g++ {
		wg.Add(1)
		go func(g int) {
			defer wg.Done()
			for i := 0; i < 1000; i++ {
				k := (g + i) % 100
				m.Store(k, i)
				m.Load(k)
				m.LoadOrStore(k, i)
				if i%7 == 0 {
					m.CompareAndSwap(k, i, i+1)
				}
				if i%11 == 0 {
					m.Delete(k)
				}
				m.Range(func(key, value int) bool { return true })
			}
		}(g)
	}
	wg.Wait()
	if m.Len() != len(m.Keys()) {
		t.Fatalf("Len=%d Keys=%d", m.Len(), len(m.Keys()))
	}
}
