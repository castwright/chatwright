package main

import (
	"bytes"
	"debug/pe"
	le "encoding/binary"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"sort"
	"testing"
)

const (
	rtIcon      = 3
	rtGroupIcon = 14
)

// Each Windows build carries assets/icon.ico, and only that: the .ico
// rebuilt from the executable's resources is byte for byte the file.
func TestWindowsExecutableIcon(t *testing.T) {
	want, err := os.ReadFile(filepath.Join("assets", "icon.ico"))
	if err != nil {
		t.Fatal(err)
	}
	for _, arch := range []string{"amd64", "arm64"} {
		t.Run(arch, func(t *testing.T) {
			exe := filepath.Join(t.TempDir(), "chatwright.exe")
			cmd := exec.Command("go", "build", "-trimpath", "-o", exe, ".")
			cmd.Env = append(os.Environ(), "GOOS=windows", "GOARCH="+arch, "CGO_ENABLED=0")
			if out, err := cmd.CombinedOutput(); err != nil {
				t.Fatalf("go build: %v\n%s", err, out)
			}
			res, err := readResources(exe)
			if err != nil {
				t.Fatal(err)
			}
			var types []uint32
			for typ := range res {
				types = append(types, typ)
			}
			sort.Slice(types, func(i, j int) bool { return types[i] < types[j] })
			if fmt.Sprint(types) != fmt.Sprint([]uint32{rtIcon, rtGroupIcon}) {
				t.Errorf("resource types %v, want only RT_ICON and RT_GROUP_ICON", types)
			}
			if len(res[rtGroupIcon]) != 1 {
				t.Fatalf("%d icon groups, want 1", len(res[rtGroupIcon]))
			}
			for _, group := range res[rtGroupIcon] {
				got, err := rebuildICO(group, res[rtIcon])
				if err != nil {
					t.Fatal(err)
				}
				if !bytes.Equal(got, want) {
					t.Errorf("the executable's icon (%d bytes) isn't assets/icon.ico (%d bytes)", len(got), len(want))
				}
			}
		})
	}
}

// readResources returns a PE file's resources by type and ID, first
// language of each. Named (non-numeric) entries are an error: the icon
// resources use IDs.
func readResources(path string) (map[uint32]map[uint32][]byte, error) {
	f, err := pe.Open(path)
	if err != nil {
		return nil, err
	}
	defer f.Close()
	sec := f.Section(".rsrc")
	if sec == nil {
		return nil, fmt.Errorf("no .rsrc section")
	}
	data, err := sec.Data()
	if err != nil {
		return nil, err
	}
	r := rsrc{data: data, base: sec.VirtualAddress}
	out := map[uint32]map[uint32][]byte{}
	types, err := r.dir(0)
	if err != nil {
		return nil, err
	}
	for _, typ := range types {
		ids, err := r.sub(typ.offset)
		if err != nil {
			return nil, err
		}
		out[typ.id] = map[uint32][]byte{}
		for _, id := range ids {
			langs, err := r.sub(id.offset)
			if err != nil {
				return nil, err
			}
			if len(langs) == 0 {
				return nil, fmt.Errorf("resource %d/%d has no data", typ.id, id.id)
			}
			b, err := r.leaf(langs[0].offset)
			if err != nil {
				return nil, err
			}
			out[typ.id][id.id] = b
		}
	}
	return out, nil
}

type rsrc struct {
	data []byte
	base uint32
}

type rsrcEntry struct{ id, offset uint32 }

func (r rsrc) u32(off uint32) (uint32, error) {
	if int(off)+4 > len(r.data) {
		return 0, fmt.Errorf("resource offset %d out of range", off)
	}
	return le.LittleEndian.Uint32(r.data[off:]), nil
}

// dir reads an IMAGE_RESOURCE_DIRECTORY and its entries.
func (r rsrc) dir(off uint32) ([]rsrcEntry, error) {
	if int(off)+16 > len(r.data) {
		return nil, fmt.Errorf("resource directory %d out of range", off)
	}
	named := le.LittleEndian.Uint16(r.data[off+12:])
	ids := le.LittleEndian.Uint16(r.data[off+14:])
	if named != 0 {
		return nil, fmt.Errorf("named resource entries at %d", off)
	}
	var out []rsrcEntry
	for i := uint32(0); i < uint32(ids); i++ {
		e := off + 16 + 8*i
		id, err := r.u32(e)
		if err != nil {
			return nil, err
		}
		to, err := r.u32(e + 4)
		if err != nil {
			return nil, err
		}
		out = append(out, rsrcEntry{id: id, offset: to})
	}
	return out, nil
}

// sub reads the directory an entry points to; the high bit marks one.
func (r rsrc) sub(off uint32) ([]rsrcEntry, error) {
	if off&0x80000000 == 0 {
		return nil, fmt.Errorf("expected a directory at %d, found data", off)
	}
	return r.dir(off & 0x7fffffff)
}

// leaf reads an IMAGE_RESOURCE_DATA_ENTRY's bytes.
func (r rsrc) leaf(off uint32) ([]byte, error) {
	if off&0x80000000 != 0 {
		return nil, fmt.Errorf("expected data at %d, found a directory", off&0x7fffffff)
	}
	rva, err := r.u32(off)
	if err != nil {
		return nil, err
	}
	size, err := r.u32(off + 4)
	if err != nil {
		return nil, err
	}
	start := rva - r.base
	if rva < r.base || int(start)+int(size) > len(r.data) {
		return nil, fmt.Errorf("resource data at RVA %#x (%d bytes) out of range", rva, size)
	}
	return r.data[start : start+size], nil
}

// rebuildICO turns a GRPICONDIR and its RT_ICON images back into an .ico
// file: the same 6-byte header, each 14-byte entry widened to 16 with the
// image's offset, then the images in order.
func rebuildICO(group []byte, icons map[uint32][]byte) ([]byte, error) {
	if len(group) < 6 {
		return nil, fmt.Errorf("icon group too short")
	}
	n := int(le.LittleEndian.Uint16(group[4:]))
	if len(group) != 6+14*n {
		return nil, fmt.Errorf("icon group is %d bytes for %d images", len(group), n)
	}
	var head, body bytes.Buffer
	head.Write(group[:6])
	offset := uint32(6 + 16*n)
	for i := 0; i < n; i++ {
		e := group[6+14*i : 6+14*(i+1)]
		img, ok := icons[uint32(le.LittleEndian.Uint16(e[12:]))]
		if !ok {
			return nil, fmt.Errorf("icon group names image %d, which isn't there", le.LittleEndian.Uint16(e[12:]))
		}
		if le.LittleEndian.Uint32(e[8:]) != uint32(len(img)) {
			return nil, fmt.Errorf("icon group says %d bytes, image is %d", le.LittleEndian.Uint32(e[8:]), len(img))
		}
		head.Write(e[:12])
		le.Write(&head, le.LittleEndian, offset)
		offset += uint32(len(img))
		body.Write(img)
	}
	head.Write(body.Bytes())
	return head.Bytes(), nil
}
