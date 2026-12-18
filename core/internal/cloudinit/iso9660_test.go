package cloudinit

import (
	"bytes"
	"os"
	"path/filepath"
	"testing"
)

func TestWriteCIDATAISO(t *testing.T) {
	tmp := t.TempDir()
	isoPath := filepath.Join(tmp, "seed.iso")
	err := WriteCIDATAISO(isoPath, "cidata", map[string][]byte{
		"meta-data":      []byte("instance-id: test-1\nlocal-hostname: test\n"),
		"user-data":      []byte("#cloud-config\nhostname: test\n"),
		"network-config": []byte("version: 2\n"),
	})
	if err != nil {
		t.Fatalf("WriteCIDATAISO failed: %v", err)
	}
	data, err := os.ReadFile(isoPath)
	if err != nil {
		t.Fatalf("read iso: %v", err)
	}
	if len(data)%2048 != 0 {
		t.Fatalf("iso size %d not aligned to 2048", len(data))
	}
	// 检查 PVD 魔数与卷标 cidata
	pvd := data[16*2048 : 17*2048]
	if string(pvd[1:6]) != "CD001" {
		t.Fatalf("missing CD001 signature")
	}
	if !bytes.HasPrefix(pvd[40:72], []byte("cidata")) {
		t.Fatalf("unexpected volume id: %q", string(pvd[40:72]))
	}
	// 检查 Rock Ridge NM 条目包含真实文件名
	root := data[20*2048 : 21*2048]
	for _, want := range []string{"meta-data", "user-data", "network-config"} {
		if !bytes.Contains(root, []byte(want)) {
			t.Fatalf("root directory missing Rock Ridge filename %q", want)
		}
	}
}
