// Package zslice
// @Description 封装一个可线程安全的Slice
// 提供常见操作方法，如 Append, Get, Set, Len, Delete, Range 等
// 未使用分段锁，如果 slice 很大会影响效率
// 部分实测数据参考（8核8GB云服环境测试）:
//
//  1. 小于1k元素，100并发写，几乎无影响；
//  2. 10k元素左右时，100并发写，QPS ≈ 5k~10k
//  3. 100k元素，100并发写， QPS 骤降至 500~1k（因扩容+锁竞争），不建议使用
//
// 回调类方法（Range/Find/FindAll/Count/Sort/DeleteBy）不会持锁调用用户回调，
// 回调中可以安全调用 Slice 的其他方法；迭代类回调基于调用开始时的快照（弱一致），
// Sort/DeleteBy 若检测到并发修改会自动基于新快照重试。
//
// @Author  55
// @Date  2025/12/28
package zslice

import (
	"sort"
	"sync"
)

// Slice 是一个线程安全的 slice 封装
type Slice[T any] struct {
	data    []T
	mu      sync.RWMutex
	version uint64 // 写操作版本号，用于回调操作检测并发修改
}

// NewSlice 创建一个新的线程安全 slice
func NewSlice[T any]() *Slice[T] {
	return &Slice[T]{
		data: make([]T, 0),
	}
}

// Append 向 slice 末尾追加元素
func (s *Slice[T]) Append(item ...T) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.data = append(s.data, item...)
	s.version++
}

// Get 获取指定索引的元素
func (s *Slice[T]) Get(index int) (T, bool) {
	s.mu.RLock()
	defer s.mu.RUnlock()
	if index < 0 || index >= len(s.data) {
		var zero T
		return zero, false
	}
	return s.data[index], true
}

// Set 设置指定索引的元素
func (s *Slice[T]) Set(index int, item T) bool {
	s.mu.Lock()
	defer s.mu.Unlock()
	if index < 0 || index >= len(s.data) {
		return false
	}
	s.data[index] = item
	s.version++
	return true
}

// Len 获取 slice 长度
func (s *Slice[T]) Len() int {
	s.mu.RLock()
	defer s.mu.RUnlock()
	return len(s.data)
}

// Delete 删除指定索引的元素
func (s *Slice[T]) Delete(index int) bool {
	s.mu.Lock()
	defer s.mu.Unlock()
	if index < 0 || index >= len(s.data) {
		return false
	}
	s.removeAtLocked(index)
	s.version++
	return true
}

// removeAtLocked 删除指定索引元素并清零尾部引用（调用方需持有写锁）
func (s *Slice[T]) removeAtLocked(index int) {
	copy(s.data[index:], s.data[index+1:])
	var zero T
	s.data[len(s.data)-1] = zero
	s.data = s.data[:len(s.data)-1]
}

// snapshot 返回当前数据的副本及版本号
func (s *Slice[T]) snapshot() ([]T, uint64) {
	s.mu.RLock()
	defer s.mu.RUnlock()
	cp := make([]T, len(s.data))
	copy(cp, s.data)
	return cp, s.version
}

// DeleteBy 删除指定值（自定义相等判断）。
// 回调在锁外基于快照执行；若期间数据被并发修改会自动重试。
func (s *Slice[T]) DeleteBy(equal func(T) bool) int {
	for {
		snap, ver := s.snapshot()
		indices := make([]int, 0)
		for i, item := range snap {
			if equal(item) {
				indices = append(indices, i)
			}
		}
		if len(indices) == 0 {
			return 0
		}

		s.mu.Lock()
		if s.version != ver {
			s.mu.Unlock()
			continue
		}
		for j := len(indices) - 1; j >= 0; j-- {
			s.removeAtLocked(indices[j])
		}
		s.version++
		count := len(indices)
		s.mu.Unlock()
		return count
	}
}

// Clear 清空切片，线程安全
func (s *Slice[T]) Clear() {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.data = nil // 更彻底地释放内存
	s.version++
}

// Range 遍历 slice（基于快照，回调中可安全调用 Slice 方法）
func (s *Slice[T]) Range(f func(index int, item T) bool) {
	snap, _ := s.snapshot()
	for i, item := range snap {
		if !f(i, item) {
			break
		}
	}
}

// ToSlice 返回当前 slice 的线程安全快照副本
func (s *Slice[T]) ToSlice() []T {
	snap, _ := s.snapshot()
	return snap
}

// Sort 按自定义比较函数排序。
// 比较回调在锁外执行；若排序期间数据被并发修改会自动基于新快照重试。
func (s *Slice[T]) Sort(less func(T, T) bool) {
	for {
		snap, ver := s.snapshot()
		sort.Slice(snap, func(i, j int) bool {
			return less(snap[i], snap[j])
		})

		s.mu.Lock()
		if s.version != ver {
			s.mu.Unlock()
			continue
		}
		s.data = snap
		s.version++
		s.mu.Unlock()
		return
	}
}

// Find 查找满足条件的第一个元素（基于快照）
func (s *Slice[T]) Find(predicate func(T) bool) (T, bool) {
	snap, _ := s.snapshot()
	for _, item := range snap {
		if predicate(item) {
			return item, true
		}
	}
	var zero T
	return zero, false
}

// FindAll 查找所有满足条件的元素（基于快照）
func (s *Slice[T]) FindAll(predicate func(T) bool) []T {
	snap, _ := s.snapshot()
	result := make([]T, 0)
	for _, item := range snap {
		if predicate(item) {
			result = append(result, item)
		}
	}
	return result
}

// Count 统计满足条件的元素个数（基于快照）
func (s *Slice[T]) Count(predicate func(T) bool) int {
	snap, _ := s.snapshot()
	count := 0
	for _, item := range snap {
		if predicate(item) {
			count++
		}
	}
	return count
}
