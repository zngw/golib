package crypt

import (
	"crypto/aes"
	"crypto/cipher"
	"crypto/rand"
	"encoding/base64"
	"encoding/hex"
	"fmt"
	"io"

	"github.com/zngw/golib/str"
)

// GcmEncrypt 使用Aes-Gcm加密明文，出错时返回空字符串。
// 加密成功时输出 base64(初始化向量+密文)
func GcmEncrypt(plaintext, secretKey string) (string, error) {
	// 需要解码
	key, err := hex.DecodeString(secretKey)
	if err != nil {
		return "", fmt.Errorf("invalid secret key hex: %w", err)
	}
	block, err := aes.NewCipher(key)
	if err != nil {
		return "", err
	}

	gcm, err := cipher.NewGCM(block)
	if err != nil {
		return "", err
	}

	nonce := make([]byte, gcm.NonceSize())
	if _, err = io.ReadFull(rand.Reader, nonce); err != nil {
		return "", err
	}

	cipherText := gcm.Seal(nonce, nonce, str.ToBytes(plaintext), nil)

	encoded := base64.StdEncoding.EncodeToString(cipherText)
	return encoded, nil
}

// GcmDecrypt 使用Aes-Gcm解密，出错时返回空字符串和错误
// ciphertext 为 base64(初始化向量+密文)
func GcmDecrypt(ciphertext, secretKey string) (string, error) {
	key, err := hex.DecodeString(secretKey)
	if err != nil {
		return "", fmt.Errorf("invalid secret key hex: %w", err)
	}
	block, err := aes.NewCipher(key)
	if err != nil {
		return "", err
	}

	gcm, err := cipher.NewGCM(block)
	if err != nil {
		return "", err
	}

	encryptBytes, err := base64.StdEncoding.DecodeString(ciphertext)
	if err != nil {
		return "", err
	}

	if len(encryptBytes) < gcm.NonceSize() {
		return "", fmt.Errorf("ciphertext too short")
	}

	plaintext, err := gcm.Open(nil, encryptBytes[:gcm.NonceSize()], encryptBytes[gcm.NonceSize():], nil)
	if err != nil {
		return "", err
	}

	return string(plaintext), nil
}

// AesEcbEncrypt [遗留兼容] ECB模式不安全，相同明文块产生相同密文块，新代码请使用 GcmEncrypt。
// 使用pkcs填充，以base64格式输出
func AesEcbEncrypt(plaintext, key string) (string, error) {
	block, err := aes.NewCipher([]byte(key))
	if err != nil {
		return "", err
	}
	data := pkcs5Padding([]byte(plaintext), block.BlockSize())
	decrypted := make([]byte, len(data))
	size := block.BlockSize()

	for bs, be := 0, size; bs < len(data); bs, be = bs+size, be+size {
		block.Encrypt(decrypted[bs:be], data[bs:be])
	}

	return base64.StdEncoding.EncodeToString(decrypted), nil
}

// AesEcbDecrypt [遗留兼容] ECB模式不安全，新代码请使用 GcmDecrypt。
// 使用pkcs填充，秘文为base64格式输入
func AesEcbDecrypt(ciphertext, key string) (result string, err error) {
	defer func() {
		if r := recover(); r != nil {
			err = fmt.Errorf("aes ecb decrypt panic: %v", r)
		}
	}()

	encryptBytes, err := base64.StdEncoding.DecodeString(ciphertext)
	if err != nil {
		return
	}

	block, err := aes.NewCipher([]byte(key))
	if err != nil {
		return
	}

	size := block.BlockSize()
	if len(encryptBytes) == 0 || len(encryptBytes)%size != 0 {
		return "", fmt.Errorf("invalid aes ecb ciphertext length")
	}

	decrypted := make([]byte, len(encryptBytes))
	for bs, be := 0, size; bs < len(encryptBytes); bs, be = bs+size, be+size {
		block.Decrypt(decrypted[bs:be], encryptBytes[bs:be])
	}

	plain, err := pkcs5UnPadding(decrypted, size)
	if err != nil {
		return "", err
	}
	return string(plain), nil
}

// pkcs5UnPadding 校验并去除 PKCS#5/PKCS#7 填充
func pkcs5UnPadding(origData []byte, blockSize int) ([]byte, error) {
	if blockSize <= 0 || len(origData) == 0 || len(origData)%blockSize != 0 {
		return nil, fmt.Errorf("invalid padded data length")
	}
	number := int(origData[len(origData)-1])
	if number == 0 || number > blockSize || number > len(origData) {
		return nil, fmt.Errorf("invalid padding")
	}
	for _, b := range origData[len(origData)-number:] {
		if int(b) != number {
			return nil, fmt.Errorf("invalid padding")
		}
	}
	return origData[:len(origData)-number], nil
}

// pks5填充的尾部数据（总是返回新切片，不改写调用方底层数组）
func pkcs5Padding(ciphertext []byte, blockSize int) []byte {
	padding := blockSize - len(ciphertext)%blockSize
	out := make([]byte, len(ciphertext)+padding)
	copy(out, ciphertext)
	for i := len(ciphertext); i < len(out); i++ {
		out[i] = byte(padding)
	}
	return out
}
