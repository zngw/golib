// Package str
// @Description 一些字符串与数字转换方法
// @Author  55
// @Date  2022/5/30
package str

import (
	"crypto/rand"
	"encoding/json"
	"fmt"
	"math"
	"math/big"
	"strconv"
)

var (
	maxInt = int64(^uint(0) >> 1)
	minInt = -maxInt - 1
)

// StringToInt 字符串转整型
func StringToInt(str string) (i int) {
	i64, err := strconv.ParseInt(str, 10, strconv.IntSize)
	if err != nil {
		return
	}

	i = int(i64)
	return
}

// StringToFloat 字符串转浮点型
func StringToFloat(str string) (f float64) {
	f, err := strconv.ParseFloat(str, 64)
	if err != nil {
		return
	}

	return
}

func ToFloat64(v any) float64 {
	switch n := v.(type) {
	case float64:
		return n
	case int:
		return float64(n)
	case int8:
		return float64(n)
	case int16:
		return float64(n)
	case int32:
		return float64(n)
	case int64:
		return float64(n)
	case uint:
		return float64(n)
	case uint8:
		return float64(n)
	case uint16:
		return float64(n)
	case uint32:
		return float64(n)
	case uint64:
		return float64(n)
	case float32:
		return float64(n)
	case string:
		return StringToFloat(n)
	}
	return 0
}

const (
	maxInt64 = int64(1<<63 - 1)
	minInt64 = int64(-1 << 63)
)

// floatToInt64 校验 float 是否可无损范围转换为 int64（允许小数截断）
func floatToInt64(f float64) (int64, error) {
	if math.IsNaN(f) || math.IsInf(f, 0) || f < float64(minInt64) || f >= -float64(minInt64) {
		return 0, fmt.Errorf("value %v overflows int64", f)
	}
	return int64(f), nil
}

// ToIntE 将任意类型转成 int，溢出或不支持的类型返回错误
func ToIntE(v any) (int, error) {
	switch n := v.(type) {
	case int:
		return n, nil
	case int8:
		return int(n), nil
	case int16:
		return int(n), nil
	case int32:
		return int(n), nil
	case int64:
		if n < minInt || n > maxInt {
			return 0, fmt.Errorf("value %d overflows int", n)
		}
		return int(n), nil
	case uint:
		if uint64(n) > uint64(maxInt) {
			return 0, fmt.Errorf("value %d overflows int", n)
		}
		return int(n), nil
	case uint8:
		return int(n), nil
	case uint16:
		return int(n), nil
	case uint32:
		if uint64(n) > uint64(maxInt) {
			return 0, fmt.Errorf("value %d overflows int", n)
		}
		return int(n), nil
	case uint64:
		if n > uint64(maxInt) {
			return 0, fmt.Errorf("value %d overflows int", n)
		}
		return int(n), nil
	case float32:
		i64, err := floatToInt64(float64(n))
		if err != nil {
			return 0, err
		}
		if i64 < minInt || i64 > maxInt {
			return 0, fmt.Errorf("value %v overflows int", n)
		}
		return int(i64), nil
	case float64:
		i64, err := floatToInt64(n)
		if err != nil {
			return 0, err
		}
		if i64 < minInt || i64 > maxInt {
			return 0, fmt.Errorf("value %v overflows int", n)
		}
		return int(i64), nil
	case string:
		i64, err := strconv.ParseInt(n, 10, strconv.IntSize)
		if err != nil {
			return 0, err
		}
		return int(i64), nil
	}
	return 0, fmt.Errorf("unsupported type %T", v)
}

func ToInt(v any) int {
	i, err := ToIntE(v)
	if err != nil {
		return 0
	}
	return i
}

// ToInt64E 将任意类型转成 int64，溢出或不支持的类型返回错误
func ToInt64E(v any) (int64, error) {
	switch n := v.(type) {
	case int:
		return int64(n), nil
	case int8:
		return int64(n), nil
	case int16:
		return int64(n), nil
	case int32:
		return int64(n), nil
	case int64:
		return n, nil
	case uint:
		if uint64(n) > uint64(maxInt64) {
			return 0, fmt.Errorf("value %d overflows int64", n)
		}
		return int64(n), nil
	case uint8:
		return int64(n), nil
	case uint16:
		return int64(n), nil
	case uint32:
		return int64(n), nil
	case uint64:
		if n > uint64(maxInt64) {
			return 0, fmt.Errorf("value %d overflows int64", n)
		}
		return int64(n), nil
	case float32:
		return floatToInt64(float64(n))
	case float64:
		return floatToInt64(n)
	case string:
		return strconv.ParseInt(n, 10, 64)
	}
	return 0, fmt.Errorf("unsupported type %T", v)
}

func ToInt64(v any) int64 {
	i, err := ToInt64E(v)
	if err != nil {
		return 0
	}
	return i
}

// ToStringE any类型转成字符串，非基础类型用json格式，转换失败返回错误
func ToStringE(a any) (string, error) {
	switch v := a.(type) {
	case bool:
		return strconv.FormatBool(v), nil
	case string:
		return v, nil
	case int:
		return strconv.Itoa(v), nil
	case int8:
		return strconv.FormatInt(int64(v), 10), nil
	case int16:
		return strconv.FormatInt(int64(v), 10), nil
	case int32:
		return strconv.FormatInt(int64(v), 10), nil
	case int64:
		return strconv.FormatInt(v, 10), nil
	case uint:
		return strconv.FormatUint(uint64(v), 10), nil
	case uint8:
		return strconv.FormatUint(uint64(v), 10), nil
	case uint16:
		return strconv.FormatUint(uint64(v), 10), nil
	case uint32:
		return strconv.FormatUint(uint64(v), 10), nil
	case uint64:
		return strconv.FormatUint(v, 10), nil
	case uintptr:
		return strconv.FormatUint(uint64(v), 10), nil
	case float32:
		return strconv.FormatFloat(float64(v), 'f', -1, 32), nil
	case float64:
		return strconv.FormatFloat(v, 'f', -1, 64), nil
	case complex64, complex128:
		return fmt.Sprintf("%v", v), nil
	case []byte:
		return string(v), nil
	default:
		// 非基础类型转成 json
		d, err := json.Marshal(v)
		if err != nil {
			return "", err
		}
		return string(d), nil
	}
}

// ToString any类型转成字符串，非基础类型用json格式；JSON 序列化失败时回退 fmt.Sprint
func ToString(a any) string {
	s, err := ToStringE(a)
	if err != nil {
		return fmt.Sprint(a)
	}
	return s
}

// ToBytes []byte返回副本，其他的先转成字符串再转[]byte
func ToBytes(a any) []byte {
	switch v := a.(type) {
	case []byte:
		if v == nil {
			return nil
		}
		out := make([]byte, len(v))
		copy(out, v)
		return out
	case string:
		return []byte(v)
	default:
		return []byte(ToString(a))
	}
}

// RandString 使用crypto/rand生成指定长度的密码安全随机字符串
func RandString(codeLen int) string {
	if codeLen <= 0 {
		return ""
	}
	rawStr := "abcdefghijklmnopqrstuvwxyzABCDEFGHIJKLMNOPQRSTUVWXYZ0123456789_"
	rawStrLen := big.NewInt(int64(len(rawStr)))
	buf := make([]byte, codeLen)
	for i := range buf {
		n, err := rand.Int(rand.Reader, rawStrLen)
		if err != nil {
			panic("crypto/rand failed: " + err.Error())
		}
		buf[i] = rawStr[n.Int64()]
	}
	return string(buf)
}
