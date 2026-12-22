package core

import "golang.org/x/crypto/blake2b"

func blake2bSum512(data []byte) [64]byte {
	return blake2b.Sum512(data)
}
