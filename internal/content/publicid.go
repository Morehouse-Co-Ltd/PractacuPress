package content

import (
	"crypto/rand"
	"math/big"
	"strconv"
)

const publicIDLength = 18

var publicIDAlphabet = []byte("0123456789abcdefghijklmnopqrstuvwxyz")

// newPublicID returns the opaque 18-character letters-and-digits key used by the
// plain /?p=<key> permalink. The storage id is a ULID and must never be exposed as
// that key; the larger random space also makes guessing another item's address
// impractically unlikely.
func newPublicID() (string, error) {
	for {
		buf := make([]byte, publicIDLength)
		if _, err := rand.Read(buf); err != nil {
			return "", err
		}
		hasDigit := false
		hasLetter := false
		for i := range buf {
			c := publicIDAlphabet[int(buf[i])%len(publicIDAlphabet)]
			buf[i] = c
			if c >= '0' && c <= '9' {
				hasDigit = true
			} else {
				hasLetter = true
			}
		}
		if hasDigit && hasLetter {
			return string(buf), nil
		}
	}
}

// newNumericID returns the eight-digit random decimal key used by
// /archives/<id>. The range starts at 10000000 so formatting never drops a
// leading zero when the value is treated as a number.
func newNumericID() (string, error) {
	n, err := rand.Int(rand.Reader, big.NewInt(90_000_000))
	if err != nil {
		return "", err
	}
	return strconv.FormatInt(n.Int64()+10_000_000, 10), nil
}
