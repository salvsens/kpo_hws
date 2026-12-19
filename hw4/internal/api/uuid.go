package api

import (
	"crypto/rand"
	"encoding/hex"
)

const (
	uuidRawBytes     = 16
	uuidVersionByte  = 6
	uuidVariantByte  = 8
	uuidVersionMask  = 0x0f
	uuidVersion4Bits = 0x40
	uuidVariantMask  = 0x3f
	uuidVariantBits  = 0x80
)

// NewUUID generates a random RFC 4122 version 4 UUID string in lowercase.
func NewUUID() string {
	var raw [uuidRawBytes]byte
	_, _ = rand.Read(raw[:]) // crypto/rand.Read never returns an error in Go 1.24+.

	raw[uuidVersionByte] = (raw[uuidVersionByte] & uuidVersionMask) | uuidVersion4Bits
	raw[uuidVariantByte] = (raw[uuidVariantByte] & uuidVariantMask) | uuidVariantBits

	var buf [uuidLength]byte
	hex.Encode(buf[0:8], raw[0:4])
	buf[uuidHyphenPos1] = '-'
	hex.Encode(buf[9:13], raw[4:6])
	buf[uuidHyphenPos2] = '-'
	hex.Encode(buf[14:18], raw[6:8])
	buf[uuidHyphenPos3] = '-'
	hex.Encode(buf[19:23], raw[8:10])
	buf[uuidHyphenPos4] = '-'
	hex.Encode(buf[24:36], raw[10:16])

	return string(buf[:])
}
