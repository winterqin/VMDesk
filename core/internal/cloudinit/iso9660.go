package cloudinit

import (
	"bytes"
	"encoding/binary"
	"fmt"
	"os"
	"strings"
	"time"
)

const sectorSize = 2048

type isoFile struct {
	name string
	data []byte
}

// WriteCIDATAISO 使用纯 Go 生成带 Rock Ridge (NM/SP/PX) 的 ISO9660 镜像，
// 供 Linux cloud-init NoCloud 数据源挂载（卷标 cidata，零外部工具依赖）。
func WriteCIDATAISO(path string, volumeID string, files map[string][]byte) error {
	if volumeID == "" {
		volumeID = "cidata"
	}
	var list []isoFile
	// 固定顺序保证确定性输出
	order := []string{"meta-data", "user-data", "network-config"}
	seen := map[string]bool{}
	for _, k := range order {
		if d, ok := files[k]; ok {
			list = append(list, isoFile{name: k, data: d})
			seen[k] = true
		}
	}
	for k, d := range files {
		if !seen[k] {
			list = append(list, isoFile{name: k, data: d})
		}
	}

	// 布局：
	// Sectors 0..15 : System Area (zeros)
	// Sector 16     : Primary Volume Descriptor
	// Sector 17     : Volume Descriptor Set Terminator
	// Sector 18     : Path Table L
	// Sector 19     : Path Table M
	// Sector 20     : Root Directory (1 sector 足够放 3~10 个文件)
	// Sector 21+    : 各文件内容（按 2048 字节对齐）
	const (
		pvdSector      = 16
		termSector     = 17
		pathTableLSect = 18
		pathTableMSect = 19
		rootDirSector  = 20
		firstDataSect  = 21
	)

	now := time.Now().UTC()
	fileSectors := make([]uint32, len(list))
	curSector := uint32(firstDataSect)
	for i, f := range list {
		fileSectors[i] = curSector
		nSectors := uint32((len(f.data) + sectorSize - 1) / sectorSize)
		if nSectors == 0 {
			nSectors = 1
		}
		curSector += nSectors
	}
	totalSectors := curSector

	// 构造根目录区（Sector 20）
	var rootBuf bytes.Buffer
	// "." 条目（附带 Rock Ridge SP 标记启用 SUSP）
	dotSU := buildSUSPSharingProtocol()
	dotSU = append(dotSU, buildRockRidgePX(0o040755, 2)...)
	rootBuf.Write(buildDirRecord(rootDirSector, sectorSize, now, 0x02, []byte{0x00}, dotSU))

	// ".." 条目
	dotdotSU := buildRockRidgePX(0o040755, 2)
	rootBuf.Write(buildDirRecord(rootDirSector, sectorSize, now, 0x02, []byte{0x01}, dotdotSU))

	// 各文件条目（同时写入合规 ISO 8.3 名和 Rock Ridge NM 真实小写文件名）
	for i, f := range list {
		isoName := makeISO9660ShortName(f.name, i)
		su := buildRockRidgePX(0o100444, 1)
		su = append(su, buildRockRidgeNM(f.name)...)
		rootBuf.Write(buildDirRecord(fileSectors[i], uint32(len(f.data)), now, 0x00, []byte(isoName), su))
	}
	if rootBuf.Len() > sectorSize {
		return fmt.Errorf("cloud-init root directory exceeded single sector (%d bytes)", rootBuf.Len())
	}
	rootSectorBytes := make([]byte, sectorSize)
	copy(rootSectorBytes, rootBuf.Bytes())

	// 构造 Path Table (L & M) - 只有根目录 1 项（10 字节）
	ptL := make([]byte, sectorSize)
	ptL[0] = 1 // len(dir_id)
	ptL[1] = 0 // ext attr len
	binary.LittleEndian.PutUint32(ptL[2:6], rootDirSector)
	binary.LittleEndian.PutUint16(ptL[6:8], 1) // parent = 1
	ptL[8] = 0x00
	ptL[9] = 0x00

	ptM := make([]byte, sectorSize)
	ptM[0] = 1
	ptM[1] = 0
	binary.BigEndian.PutUint32(ptM[2:6], rootDirSector)
	binary.BigEndian.PutUint16(ptM[6:8], 1)
	ptM[8] = 0x00
	ptM[9] = 0x00

	// 构造 PVD (Sector 16)
	pvd := make([]byte, sectorSize)
	pvd[0] = 0x01
	copy(pvd[1:6], "CD001")
	pvd[6] = 0x01
	putPaddedASCII(pvd[8:40], "LINUX")
	putPaddedASCII(pvd[40:72], volumeID)
	putBothUint32(pvd[80:88], totalSectors)
	putBothUint16(pvd[120:124], 1) // volume set size
	putBothUint16(pvd[124:128], 1) // volume seq number
	putBothUint16(pvd[128:132], sectorSize)
	putBothUint32(pvd[132:140], 10) // path table size
	binary.LittleEndian.PutUint32(pvd[140:144], pathTableLSect)
	binary.BigEndian.PutUint32(pvd[148:152], pathTableMSect)

	// Root directory record in PVD (34 bytes at offset 156..190)
	pvdRootRec := buildDirRecord(rootDirSector, sectorSize, now, 0x02, []byte{0x00}, nil)
	copy(pvd[156:156+len(pvdRootRec)], pvdRootRec)

	putPaddedASCII(pvd[190:318], "")
	putPaddedASCII(pvd[318:446], "VMDESK")
	putPaddedASCII(pvd[446:574], "VMDESK")
	putPaddedASCII(pvd[574:702], "VMDESK CLOUD-INIT")
	putPaddedASCII(pvd[702:739], "")
	putPaddedASCII(pvd[739:776], "")
	putPaddedASCII(pvd[776:813], "")
	putDecDateTime(pvd[813:830], now)
	putDecDateTime(pvd[830:847], now)
	copy(pvd[847:864], "0000000000000000\x00")
	copy(pvd[864:881], "0000000000000000\x00")
	pvd[881] = 0x01

	// Terminator (Sector 17)
	term := make([]byte, sectorSize)
	term[0] = 0xFF
	copy(term[1:6], "CD001")
	term[6] = 0x01

	// 写出整张镜像
	out := bytes.NewBuffer(make([]byte, 0, int(totalSectors)*sectorSize))
	out.Write(make([]byte, pvdSector*sectorSize))
	out.Write(pvd)
	out.Write(term)
	out.Write(ptL)
	out.Write(ptM)
	out.Write(rootSectorBytes)
	for _, f := range list {
		out.Write(f.data)
		rem := len(f.data) % sectorSize
		if len(f.data) == 0 {
			out.Write(make([]byte, sectorSize))
		} else if rem != 0 {
			out.Write(make([]byte, sectorSize-rem))
		}
	}

	return os.WriteFile(path, out.Bytes(), 0o644)
}

func buildDirRecord(lba uint32, size uint32, t time.Time, flags byte, fileID []byte, sysUse []byte) []byte {
	recLen := 33 + len(fileID)
	if len(fileID)%2 == 0 {
		recLen++ // padding byte when fileID length is even
	}
	recLen += len(sysUse)
	if recLen%2 != 0 {
		recLen++ // ISO9660 directory record length must be even
	}
	rec := make([]byte, recLen)
	rec[0] = byte(recLen)
	rec[1] = 0 // extended attr length
	putBothUint32(rec[2:10], lba)
	putBothUint32(rec[10:18], size)
	rec[18] = byte(t.Year() - 1900)
	rec[19] = byte(t.Month())
	rec[20] = byte(t.Day())
	rec[21] = byte(t.Hour())
	rec[22] = byte(t.Minute())
	rec[23] = byte(t.Second())
	rec[24] = 0 // UTC
	rec[25] = flags
	rec[26] = 0
	rec[27] = 0
	putBothUint16(rec[28:32], 1) // volume sequence number
	rec[32] = byte(len(fileID))
	copy(rec[33:33+len(fileID)], fileID)
	suOff := 33 + len(fileID)
	if len(fileID)%2 == 0 {
		suOff++
	}
	copy(rec[suOff:], sysUse)
	return rec
}

func buildSUSPSharingProtocol() []byte {
	// SUSP "SP" entry (7 bytes) + "ER" RRIP-1991A identifier
	sp := []byte{'S', 'P', 7, 1, 0xBE, 0xEF, 0}
	return sp
}

func buildRockRidgePX(mode uint32, nlink uint32) []byte {
	// Rock Ridge "PX" (POSIX file attributes, 36 bytes without serial)
	b := make([]byte, 36)
	b[0], b[1] = 'P', 'X'
	b[2] = 36
	b[3] = 1
	putBothUint32(b[4:12], mode)
	putBothUint32(b[12:20], nlink)
	putBothUint32(b[20:28], 0) // uid
	putBothUint32(b[28:36], 0) // gid
	return b
}

func buildRockRidgeNM(name string) []byte {
	// Rock Ridge "NM" (Alternate Name)
	b := make([]byte, 5+len(name))
	b[0], b[1] = 'N', 'M'
	b[2] = byte(len(b))
	b[3] = 1
	b[4] = 0 // flags
	copy(b[5:], name)
	return b
}

func makeISO9660ShortName(name string, idx int) string {
	// 生成合法 8.3 大写名作为回退，真实文件名由 Rock Ridge NM 提供
	var cleaned strings.Builder
	for _, r := range strings.ToUpper(name) {
		if (r >= 'A' && r <= 'Z') || (r >= '0' && r <= '9') {
			cleaned.WriteRune(r)
		} else if r == '-' || r == '_' {
			cleaned.WriteByte('_')
		}
	}
	s := cleaned.String()
	if len(s) > 7 {
		s = s[:7]
	}
	if s == "" {
		s = fmt.Sprintf("FILE%d", idx)
	}
	return fmt.Sprintf("%s%d.;1", s, idx)
}

func putBothUint16(dst []byte, v uint16) {
	binary.LittleEndian.PutUint16(dst[0:2], v)
	binary.BigEndian.PutUint16(dst[2:4], v)
}

func putBothUint32(dst []byte, v uint32) {
	binary.LittleEndian.PutUint32(dst[0:4], v)
	binary.BigEndian.PutUint32(dst[4:8], v)
}

func putPaddedASCII(dst []byte, s string) {
	for i := range dst {
		dst[i] = ' '
	}
	copy(dst, s)
}

func putDecDateTime(dst []byte, t time.Time) {
	s := fmt.Sprintf("%04d%02d%02d%02d%02d%02d00", t.Year(), t.Month(), t.Day(), t.Hour(), t.Minute(), t.Second())
	copy(dst[:16], s)
	dst[16] = 0
}
