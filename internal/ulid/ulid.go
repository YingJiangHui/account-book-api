package ulid

import (
	"crypto/rand"
	"encoding/binary"
	"time"
)

const alphabet = "0123456789ABCDEFGHJKMNPQRSTVWXYZ"

func New() string {
	ms := uint64(time.Now().UnixMilli())
	var rnd [10]byte
	_, _ = rand.Read(rnd[:])
	hi := binary.BigEndian.Uint64(append([]byte{0, 0, 0, 0, 0, 0}, rnd[0], rnd[1]))
	lo := binary.BigEndian.Uint64(rnd[2:])
	return encode(ms, 10) + encode128(hi, lo)
}

func encode(value uint64, length int) string {
	chars := make([]byte, length)
	for i := length - 1; i >= 0; i-- {
		chars[i] = alphabet[value&31]
		value >>= 5
	}
	return string(chars)
}

func encode128(hi, lo uint64) string {
	// 80-bit random -> 16 Crockford chars, matching the Python encoder.
	var buf [16]byte
	valueHi := hi
	valueLo := lo
	for i := 15; i >= 0; i-- {
		buf[i] = alphabet[valueLo&31]
		valueLo = (valueLo >> 5) | ((valueHi & 31) << 59)
		valueHi >>= 5
	}
	return string(buf[:])
}
