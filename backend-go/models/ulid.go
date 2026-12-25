package models

import (
	"context"
	"crypto/rand"
	"encoding/base32"
	"encoding/binary"

	"go.laravel.com/date"
)

var crockford = base32.NewEncoding("0123456789abcdefghjkmnpqrstvwxyz").WithPadding(base32.NoPadding)

// newULID returns the public id of a row, in lower case as PHP stores it.
func newULID(ctx context.Context) string {
	var id [16]byte
	binary.BigEndian.PutUint64(id[:8], uint64(date.Now(ctx).UnixMilli())<<16)
	rand.Read(id[6:])

	return encodeULID(id)
}

// NewULID is for a public id that goes somewhere before its row is stored.
func NewULID(ctx context.Context) string { return newULID(ctx) }

func encodeULID(id [16]byte) string {
	// 160 bits are 32 whole letters, and the first six of them are zeros.
	var padded [20]byte
	copy(padded[4:], id[:])

	return crockford.EncodeToString(padded[:])[6:]
}
