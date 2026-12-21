package apppackage

import (
	"encoding/binary"
	"errors"

	"github.com/shogo82148/androidbinary"
)

// androidbinary trusts the counts, lengths and chunk sizes it reads: it
// allocates whatever a string pool or table type header claims (gigabytes from
// a few hundred bytes), and a zero-sized chunk in resources.arsc makes its
// chunk loop spin forever. checkResourceChunks walks AndroidManifest.xml and
// resources.arsc the same way androidbinary does and rejects any count,
// length or size that does not fit inside the data, so what the library
// allocates is bounded by the entry it is given.

var errMalformedResource = errors.New("malformed binary resource")

const (
	chunkHeaderLen      = 8
	stringPoolHeaderLen = 28  // ResStringPool_header
	packageHeaderLen    = 284 // ResTable_package up to lastPublicKey
	typeHeaderPrefix    = 16  // ResTable_type / ResTable_typeSpec up to entryCount
)

// checkResourceChunks validates a binary XML document or resource table.
func checkResourceChunks(raw []byte) error {
	headerSize, size, ok := chunkBounds(raw)
	if !ok {
		return errMalformedResource
	}
	return checkChildren(raw[:size], headerSize, false)
}

// chunkBounds reads a chunk header and checks that the chunk fits in b.
func chunkBounds(b []byte) (headerSize, size int, ok bool) {
	if len(b) < chunkHeaderLen {
		return 0, 0, false
	}
	headerSize = int(binary.LittleEndian.Uint16(b[2:]))
	size64 := uint64(binary.LittleEndian.Uint32(b[4:]))
	if headerSize < chunkHeaderLen || size64 < uint64(headerSize) || size64 > uint64(len(b)) {
		return 0, 0, false
	}
	return headerSize, int(size64), true
}

// checkChildren checks the chunks laid out from offset to the end of parent.
func checkChildren(parent []byte, offset int, inPackage bool) error {
	for offset < len(parent) {
		_, size, ok := chunkBounds(parent[offset:])
		if !ok {
			return errMalformedResource
		}
		chunk := parent[offset : offset+size]
		var err error
		switch androidbinary.ChunkType(binary.LittleEndian.Uint16(chunk)) {
		case androidbinary.ResStringPoolChunkType:
			err = checkStringPool(chunk)
		case androidbinary.ResTablePackageType:
			if !inPackage {
				err = checkPackage(chunk)
			}
		case androidbinary.ResTableTypeType, androidbinary.ResTableTypeSpecType:
			if inPackage {
				err = checkEntryCount(chunk)
			}
		}
		if err != nil {
			return err
		}
		offset += size
	}
	return nil
}

// checkPackage checks a ResTable_package chunk: its type and key string
// pools, which androidbinary reads at the offsets the header gives, and its
// type chunks.
func checkPackage(chunk []byte) error {
	if len(chunk) < packageHeaderLen {
		return errMalformedResource
	}
	for _, at := range []int{268, 276} { // typeStrings, keyStrings
		off := uint64(binary.LittleEndian.Uint32(chunk[at:]))
		if off >= uint64(len(chunk)) {
			return errMalformedResource
		}
		if err := checkStringPool(chunk[off:]); err != nil {
			return err
		}
	}
	return checkChildren(chunk, int(binary.LittleEndian.Uint16(chunk[2:])), true)
}

// checkEntryCount bounds the entry count of a ResTable_type or
// ResTable_typeSpec chunk, which sizes the slices androidbinary allocates.
// Like androidbinary, a ResTable_type header shorter than its struct reads as
// zero past headerSize.
func checkEntryCount(chunk []byte) error {
	var prefix [typeHeaderPrefix]byte
	copy(prefix[:], chunk[:min(len(chunk), int(binary.LittleEndian.Uint16(chunk[2:])), typeHeaderPrefix)])
	if androidbinary.ChunkType(binary.LittleEndian.Uint16(chunk)) == androidbinary.ResTableTypeSpecType {
		copy(prefix[:], chunk[:min(len(chunk), typeHeaderPrefix)])
	}
	if 4*uint64(binary.LittleEndian.Uint32(prefix[12:])) > uint64(len(chunk)) {
		return errMalformedResource
	}
	return nil
}

// checkStringPool checks that every string a ResStringPool chunk lists lies
// inside the chunk, including its length prefix and data.
func checkStringPool(b []byte) error {
	if len(b) < stringPoolHeaderLen {
		return errMalformedResource
	}
	size := uint64(binary.LittleEndian.Uint32(b[4:]))
	if size < stringPoolHeaderLen || size > uint64(len(b)) {
		return errMalformedResource
	}
	pool := b[:size]
	strings := uint64(binary.LittleEndian.Uint32(pool[8:]))
	styles := uint64(binary.LittleEndian.Uint32(pool[12:]))
	utf8 := androidbinary.Flags(binary.LittleEndian.Uint32(pool[16:]))&androidbinary.UTF8Flag != 0
	stringsStart := uint64(binary.LittleEndian.Uint32(pool[20:]))
	if stringPoolHeaderLen+4*(strings+styles) > size {
		return errMalformedResource
	}
	for i := range strings {
		start := stringsStart + uint64(binary.LittleEndian.Uint32(pool[stringPoolHeaderLen+4*i:]))
		if start >= size || !stringFits(pool[start:], utf8) {
			return errMalformedResource
		}
	}
	return nil
}

// stringFits reports whether the length-prefixed string at the start of b,
// encoded as androidbinary reads it, lies inside b.
func stringFits(b []byte, utf8 bool) bool {
	if utf8 {
		// UTF-16 length, then UTF-8 byte length; each is one or two bytes.
		skip, _, ok := utf8Length(b)
		if !ok {
			return false
		}
		n, data, ok := utf8Length(b[skip:])
		return ok && uint64(skip+n)+data <= uint64(len(b))
	}
	if len(b) < 2 {
		return false
	}
	first := uint64(binary.LittleEndian.Uint16(b))
	n, units := uint64(2), first
	if first&0x8000 != 0 {
		if len(b) < 4 {
			return false
		}
		n, units = 4, (first&0x7fff)<<16|uint64(binary.LittleEndian.Uint16(b[2:]))
	}
	return n+2*units <= uint64(len(b))
}

// utf8Length decodes a one- or two-byte length; n is the bytes it used.
func utf8Length(b []byte) (n int, length uint64, ok bool) {
	if len(b) < 1 {
		return 0, 0, false
	}
	if b[0]&0x80 == 0 {
		return 1, uint64(b[0]), true
	}
	if len(b) < 2 {
		return 0, 0, false
	}
	return 2, uint64(b[0]&0x7f)<<8 | uint64(b[1]), true
}
