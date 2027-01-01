package pan115

// 115 proapi 加密通道（m115）：POST /app/chrome/downurl 的 data 参数与
// 响应 data 都是这套编码——16 字节随机密钥 + XOR 变换 + RSA-1024
// 分段加密（PKCS#1 v1.5 填充、公钥写死在 115 客户端里）。
// 网页端 files/download 对大文件报「文件大小超出限制」，加密通道没有
// 这个限制，Go-WDD 等工具取直链走的也是它。
// 算法形态参考 MIT 许可的 115driver pkg/crypto/m115 公开实现。

import (
	"bytes"
	"crypto/rand"
	"encoding/base64"
	"io"
	"math/big"
)

type m115Key [16]byte

var (
	m115N, _ = big.NewInt(0).SetString(
		"8686980c0f5a24c4b9d43020cd2c22703ff3f450756529058b1cf88f09b86021"+
			"36477198a6e2683149659bd122c33592fdb5ad47944ad1ea4d36c6b172aad633"+
			"8c3bb6ac6227502d010993ac967d1aef00f0c8e038de2e4d3bc2ec368af2e9f1"+
			"0a6f1eda4f7262f136420c07c331b871bf139f74f3010e3c4fe57df3afb71683", 16)
	m115E         = big.NewInt(0x10001)
	m115KeyLength = m115N.BitLen() / 8

	m115XorSeed = []byte{
		0xf0, 0xe5, 0x69, 0xae, 0xbf, 0xdc, 0xbf, 0x8a,
		0x1a, 0x45, 0xe8, 0xbe, 0x7d, 0xa6, 0x73, 0xb8,
		0xde, 0x8f, 0xe7, 0xc4, 0x45, 0xda, 0x86, 0xc4,
		0x9b, 0x64, 0x8b, 0x14, 0x6a, 0xb4, 0xf1, 0xaa,
		0x38, 0x01, 0x35, 0x9e, 0x26, 0x69, 0x2c, 0x86,
		0x00, 0x6b, 0x4f, 0xa5, 0x36, 0x34, 0x62, 0xa6,
		0x2a, 0x96, 0x68, 0x18, 0xf2, 0x4a, 0xfd, 0xbd,
		0x6b, 0x97, 0x8f, 0x4d, 0x8f, 0x89, 0x13, 0xb7,
		0x6c, 0x8e, 0x93, 0xed, 0x0e, 0x0d, 0x48, 0x3e,
		0xd7, 0x2f, 0x88, 0xd8, 0xfe, 0xfe, 0x7e, 0x86,
		0x50, 0x95, 0x4f, 0xd1, 0xeb, 0x83, 0x26, 0x34,
		0xdb, 0x66, 0x7b, 0x9c, 0x7e, 0x9d, 0x7a, 0x81,
		0x32, 0xea, 0xb6, 0x33, 0xde, 0x3a, 0xa9, 0x59,
		0x34, 0x66, 0x3b, 0xaa, 0xba, 0x81, 0x60, 0x48,
		0xb9, 0xd5, 0x81, 0x9c, 0xf8, 0x6c, 0x84, 0x77,
		0xff, 0x54, 0x78, 0x26, 0x5f, 0xbe, 0xe8, 0x1e,
		0x36, 0x9f, 0x34, 0x80, 0x5c, 0x45, 0x2c, 0x9b,
		0x76, 0xd5, 0x1b, 0x8f, 0xcc, 0xc3, 0xb8, 0xf5,
	}
	m115ClientKey = []byte{
		0x78, 0x06, 0xad, 0x4c, 0x33, 0x86, 0x5d, 0x18,
		0x4c, 0x01, 0x3f, 0x46,
	}
)

func m115GenerateKey() m115Key {
	var key m115Key
	_, _ = io.ReadFull(rand.Reader, key[:])
	return key
}

func m115Encode(input []byte, key m115Key) string {
	buf := make([]byte, 16+len(input))
	copy(buf, key[:])
	copy(buf[16:], input)
	m115XorTransform(buf[16:], m115DeriveKey(key[:], 4))
	m115Reverse(buf[16:])
	m115XorTransform(buf[16:], m115ClientKey)
	return base64.StdEncoding.EncodeToString(m115RSAEncrypt(buf))
}

func m115Decode(input string, key m115Key) ([]byte, error) {
	data, err := base64.StdEncoding.DecodeString(input)
	if err != nil {
		return nil, err
	}
	data = m115RSADecrypt(data)
	if len(data) < 16 {
		return nil, io.ErrUnexpectedEOF
	}
	output := make([]byte, len(data)-16)
	copy(output, data[16:])
	m115XorTransform(output, m115DeriveKey(data[:16], 12))
	m115Reverse(output)
	m115XorTransform(output, m115DeriveKey(key[:], 4))
	return output, nil
}

func m115DeriveKey(seed []byte, size int) []byte {
	key := make([]byte, size)
	for i := 0; i < size; i++ {
		key[i] = (seed[i] + m115XorSeed[size*i]) & 0xff
		key[i] ^= m115XorSeed[size*(size-i-1)]
	}
	return key
}

func m115XorTransform(data, key []byte) {
	mod := len(data) % 4
	for i := 0; i < mod; i++ {
		data[i] ^= key[i%len(key)]
	}
	for i := mod; i < len(data); i++ {
		data[i] ^= key[(i-mod)%len(key)]
	}
}

func m115Reverse(data []byte) {
	for i, j := 0, len(data)-1; i < j; i, j = i+1, j-1 {
		data[i], data[j] = data[j], data[i]
	}
}

func m115RSAEncrypt(input []byte) []byte {
	buf := &bytes.Buffer{}
	for len(input) > 0 {
		sliceSize := m115KeyLength - 11
		if sliceSize > len(input) {
			sliceSize = len(input)
		}
		m115RSAEncryptSlice(input[:sliceSize], buf)
		input = input[sliceSize:]
	}
	return buf.Bytes()
}

func m115RSAEncryptSlice(input []byte, w io.Writer) {
	padSize := m115KeyLength - len(input) - 3
	padData := make([]byte, padSize)
	_, _ = rand.Read(padData)
	buf := make([]byte, m115KeyLength)
	buf[0], buf[1] = 0, 2
	for i, b := range padData {
		buf[2+i] = b%0xff + 0x01
	}
	buf[padSize+2] = 0
	copy(buf[padSize+3:], input)
	ret := big.NewInt(0).Exp(big.NewInt(0).SetBytes(buf), m115E, m115N).Bytes()
	if fill := m115KeyLength - len(ret); fill > 0 {
		_, _ = w.Write(make([]byte, fill))
	}
	_, _ = w.Write(ret)
}

func m115RSADecrypt(input []byte) []byte {
	buf := &bytes.Buffer{}
	for len(input) > 0 {
		sliceSize := m115KeyLength
		if sliceSize > len(input) {
			sliceSize = len(input)
		}
		msg := big.NewInt(0).SetBytes(input[:sliceSize])
		ret := big.NewInt(0).Exp(msg, m115E, m115N).Bytes()
		for i, b := range ret {
			if b == 0 && i != 0 {
				_, _ = buf.Write(ret[i+1:])
				break
			}
		}
		input = input[sliceSize:]
	}
	return buf.Bytes()
}
