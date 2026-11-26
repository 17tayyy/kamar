package main

import (
	"bytes"
	"encoding/binary"
	"unicode/utf16"
)

type sized struct {
	px  int
	png []byte
}

// ico writes a Windows icon whose images are PNGs, as Windows reads them since Vista.
func ico(images []sized) []byte {
	var b bytes.Buffer
	le := func(v any) { binary.Write(&b, binary.LittleEndian, v) }
	le([3]uint16{0, 1, uint16(len(images))})
	off := 6 + 16*len(images)
	for _, im := range images {
		le([4]uint8{dim(im.px), dim(im.px), 0, 0})
		le([2]uint16{1, 32})
		le([2]uint32{uint32(len(im.png)), uint32(off)})
		off += len(im.png)
	}
	for _, im := range images {
		b.Write(im.png)
	}
	return b.Bytes()
}

func dim(px int) uint8 {
	if px >= 256 {
		return 0
	}
	return uint8(px)
}

type icnsEntry struct {
	kind string
	png  []byte
}

func icns(entries []icnsEntry) []byte {
	var body bytes.Buffer
	for _, e := range entries {
		body.WriteString(e.kind)
		binary.Write(&body, binary.BigEndian, uint32(8+len(e.png)))
		body.Write(e.png)
	}
	var b bytes.Buffer
	b.WriteString("icns")
	binary.Write(&b, binary.BigEndian, uint32(8+body.Len()))
	b.Write(body.Bytes())
	return b.Bytes()
}

type resource struct {
	kind, id, lang uint32
	data           []byte
}

const (
	rtIcon      = 3
	rtGroupIcon = 14
	rtVersion   = 16
	rtManifest  = 24
	langNeutral = 0
	langEnUS    = 1033
)

// winResources lists the resources of the Windows app: its icon in every size, its version information and its
// manifest.
func winResources(images []sized, name string, manifest []byte) []resource {
	var rs []resource
	var group bytes.Buffer
	le := func(v any) { binary.Write(&group, binary.LittleEndian, v) }
	le([3]uint16{0, 1, uint16(len(images))})
	for i, im := range images {
		rs = append(rs, resource{rtIcon, uint32(i + 1), langNeutral, im.png})
		le([4]uint8{dim(im.px), dim(im.px), 0, 0})
		le([2]uint16{1, 32})
		le(uint32(len(im.png)))
		le(uint16(i + 1))
	}
	return append(rs,
		resource{rtGroupIcon, 1, langNeutral, group.Bytes()},
		resource{rtVersion, 1, langEnUS, versionInfo(name)},
		resource{rtManifest, 1, langEnUS, manifest},
	)
}

func versionInfo(name string) []byte {
	var fixed bytes.Buffer
	// VS_FIXEDFILEINFO: signature, structure version, file and product versions (zero), flags mask, flags,
	// VOS_NT_WINDOWS32, VFT_APP, subtype and date.
	binary.Write(&fixed, binary.LittleEndian, [13]uint32{0xfeef04bd, 0x10000, 0, 0, 0, 0, 0x3f, 0, 0x40004, 1, 0, 0, 0})
	text := func(key, value string) []byte {
		v := utf16z(value)
		return verNode(key, 1, v, uint16(len(v)/2))
	}
	return verNode("VS_VERSION_INFO", 0, fixed.Bytes(), uint16(fixed.Len()),
		verNode("StringFileInfo", 1, nil, 0,
			verNode("040904b0", 1, nil, 0, text("FileDescription", name), text("ProductName", name))),
		verNode("VarFileInfo", 1, nil, 0,
			verNode("Translation", 0, []byte{0x09, 0x04, 0xb0, 0x04}, 4)))
}

func verNode(key string, kind uint16, value []byte, valueLen uint16, children ...[]byte) []byte {
	b := make([]byte, 6)
	b = append(b, utf16z(key)...)
	b = pad4(b)
	b = append(b, value...)
	for _, c := range children {
		b = append(pad4(b), c...)
	}
	binary.LittleEndian.PutUint16(b[0:], uint16(len(b)))
	binary.LittleEndian.PutUint16(b[2:], valueLen)
	binary.LittleEndian.PutUint16(b[4:], kind)
	return b
}

func utf16z(s string) []byte {
	var b []byte
	for _, u := range append(utf16.Encode([]rune(s)), 0) {
		b = binary.LittleEndian.AppendUint16(b, u)
	}
	return b
}

func pad4(b []byte) []byte {
	for len(b)%4 != 0 {
		b = append(b, 0)
	}
	return b
}

// syso writes resources as an amd64 COFF object with a .rsrc section, which go build links into a Windows binary
// when it sits in the package's folder. Resources must come sorted by kind, then id.
func syso(rs []resource) []byte {
	type node struct {
		id    uint32
		items []resource
	}
	var kinds []node
	for _, r := range rs {
		if len(kinds) == 0 || kinds[len(kinds)-1].id != r.kind {
			kinds = append(kinds, node{id: r.kind})
		}
		kinds[len(kinds)-1].items = append(kinds[len(kinds)-1].items, r)
	}
	dirSize := func(n int) int { return 16 + 8*n }
	// The tree goes level by level: the root, a directory per kind, one per id with its language, then the data
	// entries and the data itself, each at a multiple of 8.
	off := dirSize(len(kinds))
	kindOff := make([]int, len(kinds))
	for i, k := range kinds {
		kindOff[i] = off
		off += dirSize(len(k.items))
	}
	idOff := off
	off += dirSize(1) * len(rs)
	entryOff := off
	off += 16 * len(rs)
	dataOff := make([]int, len(rs))
	for i, r := range rs {
		off = (off + 7) &^ 7
		dataOff[i] = off
		off += len(r.data)
	}
	size := (off + 7) &^ 7
	sec := make([]byte, size)
	dir := func(at int, ids []uint32, targets []int, sub bool) {
		binary.LittleEndian.PutUint16(sec[at+14:], uint16(len(ids)))
		for i, id := range ids {
			t := uint32(targets[i])
			if sub {
				t |= 0x80000000
			}
			binary.LittleEndian.PutUint32(sec[at+16+8*i:], id)
			binary.LittleEndian.PutUint32(sec[at+20+8*i:], t)
		}
	}
	var ids []uint32
	for _, k := range kinds {
		ids = append(ids, k.id)
	}
	dir(0, ids, kindOff, true)
	n := 0
	for i, k := range kinds {
		var ids []uint32
		var targets []int
		for _, r := range k.items {
			ids = append(ids, r.id)
			targets = append(targets, idOff+dirSize(1)*n)
			dir(idOff+dirSize(1)*n, []uint32{r.lang}, []int{entryOff + 16*n}, false)
			n++
		}
		dir(kindOff[i], ids, targets, true)
	}
	for i, r := range rs {
		e := entryOff + 16*i
		binary.LittleEndian.PutUint32(sec[e:], uint32(dataOff[i]))
		binary.LittleEndian.PutUint32(sec[e+4:], uint32(len(r.data)))
		copy(sec[dataOff[i]:], r.data)
	}

	var b bytes.Buffer
	le := func(v any) { binary.Write(&b, binary.LittleEndian, v) }
	relocs := 60 + size
	symbols := relocs + 10*len(rs)
	le([2]uint16{0x8664, 1})
	le([3]uint32{0, uint32(symbols), 1})
	le([2]uint16{0, 0})
	b.WriteString(".rsrc\x00\x00\x00")
	le([6]uint32{0, 0, uint32(size), 60, uint32(relocs), 0})
	le([2]uint16{uint16(len(rs)), 0})
	le(uint32(0x40000040))
	b.Write(sec)
	for i := range rs {
		// IMAGE_REL_AMD64_ADDR32NB against the section's symbol: the data entry holds an RVA.
		le(uint32(entryOff + 16*i))
		le(uint32(0))
		le(uint16(3))
	}
	b.WriteString(".rsrc\x00\x00\x00")
	le(uint32(0))
	le([2]uint16{1, 0})
	le([2]uint8{3, 0})
	le(uint32(4))
	return b.Bytes()
}
