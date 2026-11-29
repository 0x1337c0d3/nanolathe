package e2e_luabos_test

import (
	"bytes"
	"encoding/binary"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"testing"
	"time"

	"github.com/nanolathe-gg/nanolathe/formats"
	"github.com/nanolathe-gg/nanolathe/internal/settings"
	"github.com/nanolathe-gg/nanolathe/vfs"
)

const (
	cobOpPushConst = uint32(0x10021001)
	cobOpReturn    = uint32(0x10065000)
)

var sideAnchorNamesOrdered = [30]string{
	"LOGO",
	"ENERGYBAR",
	"ENERGYNUM",
	"ENERGYMAX",
	"ENERGY0",
	"METALBAR",
	"METALNUM",
	"METALMAX",
	"METAL0",
	"TOTALUNITS",
	"TOTALTIME",
	"ENERGYPRODUCED",
	"ENERGYCONSUMED",
	"METALPRODUCED",
	"METALCONSUMED",
	"LOGO2",
	"UNITNAME",
	"DAMAGEBAR",
	"UNITMETALMAKE",
	"UNITMETALUSE",
	"UNITENERGYMAKE",
	"UNITENERGYUSE",
	"MISSIONTEXT",
	"UNITNAME2",
	"DAMAGEBAR2",
	"NAME",
	"DESCRIPTION",
	"RELOAD1",
	"RELOAD2",
	"RELOAD3",
}

type hpiMountSpec struct {
	Name     string
	Priority int
	Compress bool
	Files    []vfs.ArchiveFile
}

type dirMountSpec struct {
	Root     string
	Priority int
	Files    map[string][]byte
}

func archiveFilesFromMap(m map[string][]byte) []vfs.ArchiveFile {
	keys := make([]string, 0, len(m))
	for k := range m {
		keys = append(keys, k)
	}
	sort.Strings(keys)
	out := make([]vfs.ArchiveFile, 0, len(keys))
	for _, k := range keys {
		out = append(out, vfs.ArchiveFile{Path: k, Data: append([]byte(nil), m[k]...)})
	}
	return out
}

func buildHPIBytes(t *testing.T, files []vfs.ArchiveFile, compress bool) []byte {
	t.Helper()
	var buf bytes.Buffer
	err := vfs.WriteArchive(&buf, files, vfs.ArchiveWriteOptions{
		Compress: compress,
		Year:     1997,
	})
	if err != nil {
		t.Fatalf("vfs.WriteArchive: %v", err)
	}
	return buf.Bytes()
}

func writeHPIFile(t *testing.T, path string, files []vfs.ArchiveFile, compress bool) string {
	t.Helper()
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		t.Fatalf("mkdir %s: %v", filepath.Dir(path), err)
	}
	data := buildHPIBytes(t, files, compress)
	if err := os.WriteFile(path, data, 0o644); err != nil {
		t.Fatalf("write hpi %s: %v", path, err)
	}
	return path
}

func writeDirTree(t *testing.T, root string, files map[string][]byte) string {
	t.Helper()
	if root == "" {
		root = t.TempDir()
	}
	keys := make([]string, 0, len(files))
	for k := range files {
		keys = append(keys, k)
	}
	sort.Strings(keys)
	for _, rel := range keys {
		dst := filepath.Join(root, filepath.FromSlash(rel))
		if err := os.MkdirAll(filepath.Dir(dst), 0o755); err != nil {
			t.Fatalf("mkdir %s: %v", filepath.Dir(dst), err)
		}
		if err := os.WriteFile(dst, files[rel], 0o644); err != nil {
			t.Fatalf("write %s: %v", dst, err)
		}
	}
	return root
}

func mountOverlayVFS(t *testing.T, hpis []hpiMountSpec, dirs []dirMountSpec) *vfs.FS {
	t.Helper()
	fs := vfs.New()
	t.Cleanup(func() { _ = fs.Close() })

	workRoot := t.TempDir()
	for i, h := range hpis {
		name := h.Name
		if name == "" {
			name = fmt.Sprintf("pack_%d.hpi", i)
		}
		path := filepath.Join(workRoot, name)
		writeHPIFile(t, path, h.Files, h.Compress)
		if _, err := fs.MountArchive(path, h.Priority); err != nil {
			t.Fatalf("MountArchive(%s): %v", path, err)
		}
	}
	for _, d := range dirs {
		root := writeDirTree(t, d.Root, d.Files)
		if err := fs.MountDirectory(root, d.Priority); err != nil {
			t.Fatalf("MountDirectory(%s): %v", root, err)
		}
	}
	return fs
}

func buildMinimalThreeDO(t *testing.T, translateX, height int32, pieces ...string) []byte {
	t.Helper()
	if len(pieces) == 0 {
		pieces = []string{"base"}
	}
	objs := make([]formats.ThreeDOObject, len(pieces))
	for i, name := range pieces {
		firstChild := int32(-1)
		nextSibling := int32(-1)
		parent := int32(-1)
		var verts []formats.ThreeDOVertex
		var trans [3]int32
		if i == 0 {
			trans = [3]int32{translateX << 16, 0, 0}
			verts = []formats.ThreeDOVertex{{Y: height << 16}}
			if len(pieces) > 1 {
				firstChild = 1
			}
		} else {
			parent = 0
			if i+1 < len(pieces) {
				nextSibling = int32(i + 1)
			}
			verts = []formats.ThreeDOVertex{{Y: height << 15}}
		}
		objs[i] = formats.ThreeDOObject{
			Version:     1,
			Name:        name,
			Selection:   -1,
			Parent:      parent,
			FirstChild:  firstChild,
			NextSibling: nextSibling,
			Translation: trans,
			Vertices:    verts,
		}
	}
	data, err := formats.EncodeThreeDO(&formats.ThreeDO{Root: 0, Objects: objs})
	if err != nil {
		t.Fatalf("EncodeThreeDO: %v", err)
	}
	return data
}

func buildMinimalVismasksGAF(t *testing.T) []byte {
	t.Helper()
	frames := make([]formats.GAFWriteFrame, 10)
	for i := range frames {
		frames[i] = formats.GAFWriteFrame{
			Width:    4,
			Height:   4,
			Duration: 1,
			Pixels: []byte{
				1, 1, 1, 1,
				1, 1, 1, 1,
				1, 1, 1, 1,
				1, 1, 1, 1,
			},
		}
	}
	data, err := formats.EncodeGAF([]formats.GAFWriteEntry{{
		Name:   "vismask",
		Frames: frames,
	}})
	if err != nil {
		t.Fatalf("EncodeGAF(vismask): %v", err)
	}
	return data
}

func buildMinimalTNT(width, height uint32) []byte {
	data := make([]byte, 0x40)
	binary.LittleEndian.PutUint32(data[0x00:], 0x2000)
	binary.LittleEndian.PutUint32(data[0x04:], width)
	binary.LittleEndian.PutUint32(data[0x08:], height)
	binary.LittleEndian.PutUint32(data[0x28:], ^uint32(0))
	binary.LittleEndian.PutUint32(data[0x2C:], 1)
	return data
}

type cobBuildSpec struct {
	Statics       int
	Scripts       []string
	ScriptIndexes []uint32
	Pieces        []string
	Code          []uint32
}

func buildCOBBytes(spec cobBuildSpec) []byte {
	const headerSize = 44
	nScripts := len(spec.Scripts)
	nPieces := len(spec.Pieces)
	nCode := len(spec.Code)

	offScriptIndex := uint32(headerSize + nCode*4)
	offScriptNames := offScriptIndex + uint32(nScripts*4)
	offPieceNames := offScriptNames + uint32(nScripts*4)
	strStart := offPieceNames + uint32(nPieces*4)

	totalLen := int(strStart)
	for _, s := range spec.Scripts {
		totalLen += len(s) + 1
	}
	for _, p := range spec.Pieces {
		totalLen += len(p) + 1
	}

	out := make([]byte, totalLen)
	putU32 := func(off int, v uint32) {
		binary.LittleEndian.PutUint32(out[off:], v)
	}
	putU32(0x00, 4)
	putU32(0x04, uint32(nScripts))
	putU32(0x08, uint32(nPieces))
	putU32(0x0C, uint32(nCode))
	putU32(0x10, uint32(spec.Statics))
	putU32(0x14, 0) // TrailingRecordCount = 0
	putU32(0x18, offScriptIndex)
	putU32(0x1C, offScriptNames)
	putU32(0x20, offPieceNames)
	putU32(0x24, headerSize)
	if nScripts > 0 || nPieces > 0 {
		putU32(0x28, strStart)
	} else {
		putU32(0x28, 0)
	}

	for i, w := range spec.Code {
		putU32(headerSize+i*4, w)
	}
	cursor := strStart
	for i, s := range spec.Scripts {
		idx := uint32(0)
		if i < len(spec.ScriptIndexes) {
			idx = spec.ScriptIndexes[i]
		}
		putU32(int(offScriptIndex)+i*4, idx)
		putU32(int(offScriptNames)+i*4, cursor)
		copy(out[cursor:], s+"\x00")
		cursor += uint32(len(s) + 1)
	}
	for i, p := range spec.Pieces {
		putU32(int(offPieceNames)+i*4, cursor)
		copy(out[cursor:], p+"\x00")
		cursor += uint32(len(p) + 1)
	}
	return out
}

func buildMinimalCOB(pieces ...string) []byte {
	if len(pieces) == 0 {
		pieces = []string{"base"}
	}
	return buildCOBBytes(cobBuildSpec{
		Statics:       0,
		Scripts:       []string{"Create"},
		ScriptIndexes: []uint32{0},
		Pieces:        pieces,
		Code:          []uint32{cobOpPushConst, 0, cobOpReturn},
	})
}

type legacySideSpec struct {
	Name       string
	NamePrefix string
	Commander  string
	Font       string
	IntGAF     string
}

func buildSideDataTDF(baseHeight int, sides []legacySideSpec, canbuild map[string][]string) string {
	var b strings.Builder
	fmt.Fprintf(&b, "[GENERAL]\n{\n\tbaseheight=%d;\n}\n", baseHeight)
	for i, s := range sides {
		fmt.Fprintf(&b, "[SIDE%d]\n{\n", i)
		fmt.Fprintf(&b, "\tname=%s;\n", s.Name)
		fmt.Fprintf(&b, "\tnameprefix=%s;\n", s.NamePrefix)
		fmt.Fprintf(&b, "\tcommander=%s;\n", s.Commander)
		fmt.Fprintf(&b, "\tfont=%s;\n", s.Font)
		if s.IntGAF != "" {
			fmt.Fprintf(&b, "\tintgaf=%s;\n", s.IntGAF)
		}
		for idx, anchor := range sideAnchorNamesOrdered {
			fmt.Fprintf(&b, "\t[%s] { x1=%d; y1=%d; x2=%d; y2=%d; }\n", anchor, idx, idx+1, idx+10, idx+11)
		}
		b.WriteString("}\n")
	}
	b.WriteString("[CANBUILD]\n{\n")
	builders := make([]string, 0, len(canbuild))
	for k := range canbuild {
		builders = append(builders, k)
	}
	sort.Strings(builders)
	for _, builder := range builders {
		fmt.Fprintf(&b, "\t[%s]\n\t{\n", builder)
		for idx, prod := range canbuild[builder] {
			fmt.Fprintf(&b, "\t\tcanbuild%d=%s;\n", idx+1, prod)
		}
		b.WriteString("\t}\n")
	}
	b.WriteString("}\n")
	return b.String()
}

func buildMinimalLegacyCatalogMap(t *testing.T) map[string][]byte {
	t.Helper()
	files := map[string][]byte{
		"weapons/weapons.tdf": []byte(`[LASER_BASE]
{
	ID=1;
	name=Base Laser;
	range=300;
	weaponvelocity=400;
	reloadtime=1.0;
	soundstart=lasrfir1;
	soundhit=lasrhit2;
	[DAMAGE]
	{
		default=50;
	}
}
`),
		"units/armcom.fbi": []byte(`[UNITINFO]
{
	UnitName=ARMCOM;
	Name=Commander;
	Description=Command Unit;
	Side=ARM;
	ObjectName=ARMCOM;
	MaxDamage=3000;
	FootprintX=2;
	FootprintZ=2;
	BuildCostMetal=1000;
	BuildCostEnergy=5000;
	WorkerTime=300;
	Builder=1;
	CanMove=1;
	CanAttack=1;
	MovementClass=KBOT2;
	SoundCategory=ARM_COM;
	Weapon1=LASER_BASE;
	SightDistance=300;
	Corpse=ROCK01;
}
`),
		"units/armflash.fbi": []byte(`[UNITINFO]
{
	UnitName=ARMFLASH;
	Name=Flash;
	Description=Fast Assault Tank;
	Side=ARM;
	ObjectName=ARMFLASH;
	MaxDamage=500;
	FootprintX=2;
	FootprintZ=2;
	BuildCostMetal=100;
	BuildCostEnergy=900;
	CanMove=1;
	CanAttack=1;
	Downloadable=1;
	MovementClass=TANK2;
	SoundCategory=ARM_TANK;
	Weapon1=LASER_BASE;
	SightDistance=250;
}
`),
		"features/natural/rocks.tdf": []byte(`[ROCK01]
{
	Description=Rock;
	FootprintX=2;
	FootprintZ=2;
	Height=10;
	Object=ROCK01;
	Metal=25;
	Reclaimable=1;
	Blocking=1;
}
`),
		"maps/testmap.ota": []byte(`[GlobalHeader]
{
	missionname=TestMap;
	Size=8 x 8;
	numplayers=2;
	[Schema 0]
	{
		Type=Network 1;
		aiprofile=default;
		HumanMetal=1000;
		HumanEnergy=1000;
		ComputerMetal=1000;
		ComputerEnergy=1000;
	}
}
`),
		"maps/testmap.tnt": buildMinimalTNT(16, 16),
		"ai/default.txt":   []byte("plan any\nweight ARMFLASH 1.0\nlimit ARMFLASH 5\n"),
		"gamedata/moveinfo.tdf": []byte(`[CLASS0]
{
	Name=KBOT2;
	FootPrintX=2;
	FootPrintZ=2;
	MaxWaterDepth=15;
	MaxSlope=36;
}
[CLASS1]
{
	Name=TANK2;
	FootPrintX=2;
	FootPrintZ=2;
	MaxWaterDepth=10;
	MaxSlope=20;
}
`),
		"gamedata/sidedata.tdf": []byte(buildSideDataTDF(480, []legacySideSpec{
			{Name: "ARM", NamePrefix: "ARM", Commander: "ARMCOM", Font: "ARMFONT", IntGAF: "ARMINT"},
		}, map[string][]string{
			"ARMCOM": {"ARMFLASH"},
		})),
		"gamedata/los.tdf": []byte("[TABLEINFO]\n{\n\tnumtables=0;\n}\n"),
		"gamedata/sound.tdf": []byte(`[ARM_COM]
{
	select1=armcomsel;
	ok1=armcomok;
}
[ARM_TANK]
{
	select1=tanksel;
}
`),
		"gamedata/allsound.tdf": []byte(`[armcomsel]
{
	sound=armcomsel;
}
[armcomok]
{
	sound=armcomok;
}
[tanksel]
{
	sound=tanksel;
}
`),
		"download/armcom.tdf": []byte(`[ARMFLASH_DL]
{
	UNITMENU=ARMCOM;
	MENU=2;
	BUTTON=0;
	UNITNAME=ARMFLASH;
}
`),
		"gamedata/translate.tdf": []byte(`[Commander]
{
	english=Commander;
	french=Commandant;
}
`),
		"anims/vismasks.gaf":     buildMinimalVismasksGAF(t),
		"objects3d/armcom.3do":   buildMinimalThreeDO(t, 0, 12, "base", "torso"),
		"objects3d/armflash.3do": buildMinimalThreeDO(t, 0, 8, "base", "turret"),
		"objects3d/rock01.3do":   buildMinimalThreeDO(t, 0, 4, "base"),
		"scripts/armcom.cob":     buildMinimalCOB("base", "torso"),
		"scripts/armflash.cob":   buildMinimalCOB("base", "turret"),
	}
	return files
}

func mountMinimalLegacyCatalog(t *testing.T) (*vfs.FS, map[string][]byte) {
	t.Helper()
	files := buildMinimalLegacyCatalogMap(t)
	fs := mountOverlayVFS(t, []hpiMountSpec{{
		Name:     "base.hpi",
		Priority: 10,
		Compress: false,
		Files:    archiveFilesFromMap(files),
	}}, nil)
	return fs, files
}

type luaUnitSpec struct {
	UnitName        string
	Name            string
	Description     string
	Side            string
	ObjectName      string
	MovementClass   string
	SoundCategory   string
	Weapon1         string
	Corpse          string
	AIWeight        string
	MaxDamage       int
	FootprintX      int
	FootprintZ      int
	BuildCostMetal  int
	BuildCostEnergy int
	WorkerTime      int
	SightDistance   int
	Builder         bool
	CanMove         bool
	CanAttack       bool
	Downloadable    bool
	CanBuild        []string
	ExtraFields     map[string]string
}

func boolToLuaInt(v bool) int {
	if v {
		return 1
	}
	return 0
}

func buildLuaUnit(spec luaUnitSpec) string {
	var b strings.Builder
	b.WriteString("return {\n")
	fmt.Fprintf(&b, "\tunitname = %q,\n", spec.UnitName)
	if spec.Name != "" {
		fmt.Fprintf(&b, "\tname = %q,\n", spec.Name)
	}
	if spec.Description != "" {
		fmt.Fprintf(&b, "\tdescription = %q,\n", spec.Description)
	}
	if spec.Side != "" {
		fmt.Fprintf(&b, "\tside = %q,\n", spec.Side)
	}
	if spec.ObjectName != "" {
		fmt.Fprintf(&b, "\tobjectname = %q,\n", spec.ObjectName)
	}
	if spec.MovementClass != "" {
		fmt.Fprintf(&b, "\tmovementclass = %q,\n", spec.MovementClass)
	}
	if spec.SoundCategory != "" {
		fmt.Fprintf(&b, "\tsoundcategory = %q,\n", spec.SoundCategory)
	}
	if spec.Weapon1 != "" {
		fmt.Fprintf(&b, "\tweapon1 = %q,\n", spec.Weapon1)
	}
	if spec.Corpse != "" {
		fmt.Fprintf(&b, "\tcorpse = %q,\n", spec.Corpse)
	}
	if spec.AIWeight != "" {
		fmt.Fprintf(&b, "\tai_weight = %q,\n", spec.AIWeight)
	}
	fmt.Fprintf(&b, "\tmaxdamage = %d,\n", spec.MaxDamage)
	fmt.Fprintf(&b, "\tfootprintx = %d,\n", spec.FootprintX)
	fmt.Fprintf(&b, "\tfootprintz = %d,\n", spec.FootprintZ)
	fmt.Fprintf(&b, "\tbuildcostmetal = %d,\n", spec.BuildCostMetal)
	fmt.Fprintf(&b, "\tbuildcostenergy = %d,\n", spec.BuildCostEnergy)
	if spec.WorkerTime > 0 {
		fmt.Fprintf(&b, "\tworkertime = %d,\n", spec.WorkerTime)
	}
	if spec.SightDistance > 0 {
		fmt.Fprintf(&b, "\tsightdistance = %d,\n", spec.SightDistance)
	}
	fmt.Fprintf(&b, "\tbuilder = %d,\n", boolToLuaInt(spec.Builder))
	fmt.Fprintf(&b, "\tcanmove = %d,\n", boolToLuaInt(spec.CanMove))
	fmt.Fprintf(&b, "\tcanattack = %d,\n", boolToLuaInt(spec.CanAttack))
	fmt.Fprintf(&b, "\tdownloadable = %d,\n", boolToLuaInt(spec.Downloadable))
	if len(spec.CanBuild) > 0 {
		b.WriteString("\tcanbuild = { ")
		for i, c := range spec.CanBuild {
			if i > 0 {
				b.WriteString(", ")
			}
			fmt.Fprintf(&b, "%q", c)
		}
		b.WriteString(" },\n")
	}
	if len(spec.ExtraFields) > 0 {
		keys := make([]string, 0, len(spec.ExtraFields))
		for k := range spec.ExtraFields {
			keys = append(keys, k)
		}
		sort.Strings(keys)
		for _, k := range keys {
			fmt.Fprintf(&b, "\t%s = %s,\n", k, spec.ExtraFields[k])
		}
	}
	b.WriteString("}\n")
	return b.String()
}

type luaWeaponSpec struct {
	Key             string
	HasID           bool
	ID              int
	Name            string
	SoundStart      string
	SoundHit        string
	SoundWater      string
	Model           string
	Range           int
	WeaponVelocity  int
	ReloadTime      float64
	DamageDefault   int
	DamageOverrides map[string]int
	Flags           map[string]bool
	ExtraFields     map[string]string
}

func buildLuaWeaponsFile(specs ...luaWeaponSpec) string {
	var b strings.Builder
	b.WriteString("return {\n")
	for _, w := range specs {
		fmt.Fprintf(&b, "\t%s = {\n", w.Key)
		if w.HasID {
			fmt.Fprintf(&b, "\t\tid = %d,\n", w.ID)
		}
		if w.Name != "" {
			fmt.Fprintf(&b, "\t\tname = %q,\n", w.Name)
		}
		if w.Range != 0 {
			fmt.Fprintf(&b, "\t\trange = %d,\n", w.Range)
		}
		if w.WeaponVelocity != 0 {
			fmt.Fprintf(&b, "\t\tweaponvelocity = %d,\n", w.WeaponVelocity)
		}
		if w.ReloadTime != 0 {
			fmt.Fprintf(&b, "\t\treloadtime = %g,\n", w.ReloadTime)
		}
		if w.SoundStart != "" {
			fmt.Fprintf(&b, "\t\tsoundstart = %q,\n", w.SoundStart)
		}
		if w.SoundHit != "" {
			fmt.Fprintf(&b, "\t\tsoundhit = %q,\n", w.SoundHit)
		}
		if w.SoundWater != "" {
			fmt.Fprintf(&b, "\t\tsoundwater = %q,\n", w.SoundWater)
		}
		if w.Model != "" {
			fmt.Fprintf(&b, "\t\tmodel = %q,\n", w.Model)
		}
		if len(w.Flags) > 0 {
			keys := make([]string, 0, len(w.Flags))
			for k := range w.Flags {
				keys = append(keys, k)
			}
			sort.Strings(keys)
			for _, k := range keys {
				fmt.Fprintf(&b, "\t\t%s = %d,\n", k, boolToLuaInt(w.Flags[k]))
			}
		}
		if len(w.ExtraFields) > 0 {
			keys := make([]string, 0, len(w.ExtraFields))
			for k := range w.ExtraFields {
				keys = append(keys, k)
			}
			sort.Strings(keys)
			for _, k := range keys {
				fmt.Fprintf(&b, "\t\t%s = %s,\n", k, w.ExtraFields[k])
			}
		}
		b.WriteString("\t\tdamage = {\n")
		fmt.Fprintf(&b, "\t\t\tdefault = %d,\n", w.DamageDefault)
		if len(w.DamageOverrides) > 0 {
			keys := make([]string, 0, len(w.DamageOverrides))
			for k := range w.DamageOverrides {
				keys = append(keys, k)
			}
			sort.Strings(keys)
			for _, k := range keys {
				fmt.Fprintf(&b, "\t\t\t[%q] = %d,\n", k, w.DamageOverrides[k])
			}
		}
		b.WriteString("\t\t},\n")
		b.WriteString("\t},\n")
	}
	b.WriteString("}\n")
	return b.String()
}

type luaFeatureSpec struct {
	Key              string
	Description      string
	Object           string
	FeatureDead      string
	FeatureReclamate string
	FeatureBurnt     string
	FootprintX       int
	FootprintZ       int
	Height           int
	Metal            int
	Energy           int
	Damage           int
	Flamable         bool
	Blocking         bool
	Reclaimable      bool
	NoDrawUnderGray  bool
	ExtraFields      map[string]string
}

func buildLuaFeaturesFile(specs ...luaFeatureSpec) string {
	var b strings.Builder
	b.WriteString("return {\n")
	for _, f := range specs {
		fmt.Fprintf(&b, "\t[%q] = {\n", f.Key)
		if f.Description != "" {
			fmt.Fprintf(&b, "\t\tdescription = %q,\n", f.Description)
		}
		if f.Object != "" {
			fmt.Fprintf(&b, "\t\tobject = %q,\n", f.Object)
		}
		if f.FeatureDead != "" {
			fmt.Fprintf(&b, "\t\tfeaturedead = %q,\n", f.FeatureDead)
		}
		if f.FeatureReclamate != "" {
			fmt.Fprintf(&b, "\t\tfeaturereclamate = %q,\n", f.FeatureReclamate)
		}
		if f.FeatureBurnt != "" {
			fmt.Fprintf(&b, "\t\tfeatureburnt = %q,\n", f.FeatureBurnt)
		}
		fmt.Fprintf(&b, "\t\tfootprintx = %d,\n", f.FootprintX)
		fmt.Fprintf(&b, "\t\tfootprintz = %d,\n", f.FootprintZ)
		fmt.Fprintf(&b, "\t\theight = %d,\n", f.Height)
		fmt.Fprintf(&b, "\t\tmetal = %d,\n", f.Metal)
		fmt.Fprintf(&b, "\t\tenergy = %d,\n", f.Energy)
		fmt.Fprintf(&b, "\t\tdamage = %d,\n", f.Damage)
		fmt.Fprintf(&b, "\t\tflamable = %d,\n", boolToLuaInt(f.Flamable))
		fmt.Fprintf(&b, "\t\tblocking = %d,\n", boolToLuaInt(f.Blocking))
		fmt.Fprintf(&b, "\t\treclaimable = %d,\n", boolToLuaInt(f.Reclaimable))
		if f.NoDrawUnderGray {
			b.WriteString("\t\tnodrawundergray = 1,\n")
		}
		if len(f.ExtraFields) > 0 {
			keys := make([]string, 0, len(f.ExtraFields))
			for k := range f.ExtraFields {
				keys = append(keys, k)
			}
			sort.Strings(keys)
			for _, k := range keys {
				fmt.Fprintf(&b, "\t\t%s = %s,\n", k, f.ExtraFields[k])
			}
		}
		b.WriteString("\t},\n")
	}
	b.WriteString("}\n")
	return b.String()
}

type luaSideSpec struct {
	Name        string
	NamePrefix  string
	Commander   string
	Font        string
	IntGAF      string
	EnergyColor int
	MetalColor  int
}

func buildLuaSideData(baseHeight int, sides []luaSideSpec, canbuild map[string][]string) string {
	var b strings.Builder
	b.WriteString("return {\n")
	fmt.Fprintf(&b, "\tbaseheight = %d,\n", baseHeight)
	b.WriteString("\tsides = {\n")
	for _, s := range sides {
		b.WriteString("\t\t{\n")
		fmt.Fprintf(&b, "\t\t\tname = %q,\n", s.Name)
		fmt.Fprintf(&b, "\t\t\tnameprefix = %q,\n", s.NamePrefix)
		fmt.Fprintf(&b, "\t\t\tcommander = %q,\n", s.Commander)
		fmt.Fprintf(&b, "\t\t\tfont = %q,\n", s.Font)
		if s.IntGAF != "" {
			fmt.Fprintf(&b, "\t\t\tintgaf = %q,\n", s.IntGAF)
		}
		fmt.Fprintf(&b, "\t\t\tenergycolor = %d,\n", s.EnergyColor)
		fmt.Fprintf(&b, "\t\t\tmetalcolor = %d,\n", s.MetalColor)
		b.WriteString("\t\t\tanchors = {\n")
		for idx, anchor := range sideAnchorNamesOrdered {
			fmt.Fprintf(&b, "\t\t\t\t%s = { x1 = %d, y1 = %d, x2 = %d, y2 = %d },\n",
				strings.ToLower(anchor), idx, idx+1, idx+10, idx+11)
		}
		b.WriteString("\t\t\t},\n")
		b.WriteString("\t\t},\n")
	}
	b.WriteString("\t},\n")
	b.WriteString("\tcanbuild = {\n")
	builders := make([]string, 0, len(canbuild))
	for k := range canbuild {
		builders = append(builders, k)
	}
	sort.Strings(builders)
	for _, builder := range builders {
		fmt.Fprintf(&b, "\t\t[%q] = { ", builder)
		for idx, prod := range canbuild[builder] {
			if idx > 0 {
				b.WriteString(", ")
			}
			fmt.Fprintf(&b, "%q", prod)
		}
		b.WriteString(" },\n")
	}
	b.WriteString("\t},\n")
	b.WriteString("}\n")
	return b.String()
}

type luaMoveClassSpec struct {
	Name          string
	FootprintX    int
	FootprintZ    int
	MaxWaterDepth *int
	MinWaterDepth *int
	MaxSlope      *int
	BadSlope      *int
	MaxWaterSlope *int
	BadWaterSlope *int
}

func buildLuaMoveInfo(classes []luaMoveClassSpec) string {
	var b strings.Builder
	b.WriteString("return {\n\tclasses = {\n")
	for _, c := range classes {
		b.WriteString("\t\t{\n")
		fmt.Fprintf(&b, "\t\t\tname = %q,\n", c.Name)
		fmt.Fprintf(&b, "\t\t\tfootprintx = %d,\n", c.FootprintX)
		fmt.Fprintf(&b, "\t\t\tfootprintz = %d,\n", c.FootprintZ)
		if c.MaxWaterDepth != nil {
			fmt.Fprintf(&b, "\t\t\tmaxwaterdepth = %d,\n", *c.MaxWaterDepth)
		}
		if c.MinWaterDepth != nil {
			fmt.Fprintf(&b, "\t\t\tminwaterdepth = %d,\n", *c.MinWaterDepth)
		}
		if c.MaxSlope != nil {
			fmt.Fprintf(&b, "\t\t\tmaxslope = %d,\n", *c.MaxSlope)
		}
		if c.BadSlope != nil {
			fmt.Fprintf(&b, "\t\t\tbadslope = %d,\n", *c.BadSlope)
		}
		if c.MaxWaterSlope != nil {
			fmt.Fprintf(&b, "\t\t\tmaxwaterslope = %d,\n", *c.MaxWaterSlope)
		}
		if c.BadWaterSlope != nil {
			fmt.Fprintf(&b, "\t\t\tbadwaterslope = %d,\n", *c.BadWaterSlope)
		}
		b.WriteString("\t\t},\n")
	}
	b.WriteString("\t},\n}\n")
	return b.String()
}

type luaSoundCatSpec struct {
	Name   string
	Events map[string]string
}

func buildLuaSound(categories []luaSoundCatSpec) string {
	var b strings.Builder
	b.WriteString("return {\n\tcategories = {\n")
	for _, c := range categories {
		fmt.Fprintf(&b, "\t\t[%q] = {\n", c.Name)
		keys := make([]string, 0, len(c.Events))
		for k := range c.Events {
			keys = append(keys, k)
		}
		sort.Strings(keys)
		for _, k := range keys {
			fmt.Fprintf(&b, "\t\t\t%s = %q,\n", k, c.Events[k])
		}
		b.WriteString("\t\t},\n")
	}
	b.WriteString("\t},\n}\n")
	return b.String()
}

type luaSoundAliasSpec struct {
	Alias string
	Sound string
}

func buildLuaAllSound(aliases []luaSoundAliasSpec) string {
	var b strings.Builder
	b.WriteString("return {\n\taliases = {\n")
	for _, a := range aliases {
		fmt.Fprintf(&b, "\t\t[%q] = { sound = %q },\n", a.Alias, a.Sound)
	}
	b.WriteString("\t},\n}\n")
	return b.String()
}

type luaDownloadMenuSpec struct {
	Builder string
	Menu    int
	Button  int
	Product string
}

func buildLuaDownload(menus []luaDownloadMenuSpec) string {
	var b strings.Builder
	b.WriteString("return {\n\tmenus = {\n")
	for _, m := range menus {
		fmt.Fprintf(&b, "\t\t{ unitmenu = %q, menu = %d, button = %d, unitname = %q },\n",
			m.Builder, m.Menu, m.Button, m.Product)
	}
	b.WriteString("\t},\n}\n")
	return b.String()
}

type luaAIWeightDirective struct {
	Type   string
	Factor float64
}

type luaAIPlanSpec struct {
	Weights []luaAIWeightDirective
	Limits  map[string]int
}

func buildLuaAIProfile(plans map[string]luaAIPlanSpec) string {
	var b strings.Builder
	b.WriteString("return {\n")
	planNames := make([]string, 0, len(plans))
	for k := range plans {
		planNames = append(planNames, k)
	}
	sort.Strings(planNames)
	for _, pname := range planNames {
		p := plans[pname]
		fmt.Fprintf(&b, "\t%s = {\n", pname)
		b.WriteString("\t\tweights = {\n")
		for _, w := range p.Weights {
			fmt.Fprintf(&b, "\t\t\t{ %q, %g },\n", w.Type, w.Factor)
		}
		b.WriteString("\t\t},\n")
		b.WriteString("\t\tlimits = {\n")
		lkeys := make([]string, 0, len(p.Limits))
		for k := range p.Limits {
			lkeys = append(lkeys, k)
		}
		sort.Strings(lkeys)
		for _, lk := range lkeys {
			fmt.Fprintf(&b, "\t\t\t[%q] = %d,\n", lk, p.Limits[lk])
		}
		b.WriteString("\t\t},\n")
		b.WriteString("\t},\n")
	}
	b.WriteString("}\n")
	return b.String()
}

type luaModernPersonaSpec struct {
	ThinkEvery int
	Reaction   int
	APM        int
	Burst      int
	Attention  int
	Skill      int
	Ambition   int
}

func buildLuaModernAI(personas map[string]luaModernPersonaSpec, unitOverrides map[string]map[string]int) string {
	var b strings.Builder
	b.WriteString("return {\n\tpersonas = {\n")
	pnames := make([]string, 0, len(personas))
	for k := range personas {
		pnames = append(pnames, k)
	}
	sort.Strings(pnames)
	for _, k := range pnames {
		p := personas[k]
		fmt.Fprintf(&b, "\t\t%s = { think_every = %d, reaction = %d, apm = %d, burst = %d, attention = %d, skill = %d, ambition = %d },\n",
			k, p.ThinkEvery, p.Reaction, p.APM, p.Burst, p.Attention, p.Skill, p.Ambition)
	}
	b.WriteString("\t},\n\tunit_overrides = {\n")
	ukeys := make([]string, 0, len(unitOverrides))
	for k := range unitOverrides {
		ukeys = append(ukeys, k)
	}
	sort.Strings(ukeys)
	for _, u := range ukeys {
		fmt.Fprintf(&b, "\t\t[%q] = { ", u)
		fkeys := make([]string, 0, len(unitOverrides[u]))
		for fk := range unitOverrides[u] {
			fkeys = append(fkeys, fk)
		}
		sort.Strings(fkeys)
		for i, fk := range fkeys {
			if i > 0 {
				b.WriteString(", ")
			}
			fmt.Fprintf(&b, "%s = %d", fk, unitOverrides[u][fk])
		}
		b.WriteString(" },\n")
	}
	b.WriteString("\t},\n}\n")
	return b.String()
}

func buildModMetadataJSON(t *testing.T, id, name, version string, schema int, requires []string) []byte {
	t.Helper()
	doc := map[string]any{
		"schema":  schema,
		"id":      id,
		"name":    name,
		"version": version,
	}
	if len(requires) > 0 {
		doc["requires"] = requires
	}
	data, err := json.MarshalIndent(doc, "", "  ")
	if err != nil {
		t.Fatalf("marshal nanolathe-mod.json: %v", err)
	}
	return data
}

func buildInstallReceiptJSON(t *testing.T, sha256Hex string, size int64, source string) []byte {
	t.Helper()
	doc := map[string]any{
		"sha256":    sha256Hex,
		"size":      size,
		"source":    source,
		"installed": time.Date(2026, 11, 29, 0, 0, 0, 0, time.UTC).Format(time.RFC3339),
	}
	data, err := json.MarshalIndent(doc, "", "  ")
	if err != nil {
		t.Fatalf("marshal install.json: %v", err)
	}
	return data
}

func buildSettingsJSON(t *testing.T, modernAI settings.ModernAI) []byte {
	t.Helper()
	doc := map[string]any{
		"version":  settings.FileVersion,
		"modernAI": modernAI,
	}
	data, err := json.MarshalIndent(doc, "", "  ")
	if err != nil {
		t.Fatalf("marshal settings.json: %v", err)
	}
	return data
}

type featureCoverageEntry struct {
	ID           int
	Name         string
	Requirement  string
	Tier1Target  int
	Tier2Target  int
	Tier3Covered bool
	Tier4Covered bool
}

func expectedFeatureInventory() []featureCoverageEntry {
	return []featureCoverageEntry{
		{ID: 1, Name: "formats/luadata Core Lexer, Parser & Evaluator", Requirement: "ORIGINAL_REQUEST R1 / PROJECT #1", Tier1Target: 5, Tier2Target: 5, Tier3Covered: true, Tier4Covered: true},
		{ID: 2, Name: "Ordered *luadata.Table & Deterministic pairs()", Requirement: "ORIGINAL_REQUEST R1 / PROJECT #2", Tier1Target: 5, Tier2Target: 5, Tier3Covered: true, Tier4Covered: true},
		{ID: 3, Name: "formats/luadata Numeric Portability", Requirement: "ORIGINAL_REQUEST R1 / PROJECT #3", Tier1Target: 5, Tier2Target: 5, Tier3Covered: true, Tier4Covered: true},
		{ID: 4, Name: "Sandboxed require & Limits", Requirement: "ORIGINAL_REQUEST R1 / PROJECT #4", Tier1Target: 5, Tier2Target: 5, Tier3Covered: true, Tier4Covered: true},
		{ID: 5, Name: "COB-to-BOS Decompiler", Requirement: "ORIGINAL_REQUEST R2 / PROJECT #5", Tier1Target: 5, Tier2Target: 5, Tier3Covered: true, Tier4Covered: true},
		{ID: 6, Name: "BOS Preprocessor, Compiler & COB v4 Packer", Requirement: "ORIGINAL_REQUEST R2 / PROJECT #6", Tier1Target: 5, Tier2Target: 5, Tier3Covered: true, Tier4Covered: true},
		{ID: 7, Name: "VFS Unit Script Precedence (.bos vs .cob)", Requirement: "ORIGINAL_REQUEST R2 / PROJECT #7", Tier1Target: 5, Tier2Target: 5, Tier3Covered: true, Tier4Covered: true},
		{ID: 8, Name: "units/*.lua Dual-Loader", Requirement: "ORIGINAL_REQUEST R3 / PROJECT #8", Tier1Target: 5, Tier2Target: 5, Tier3Covered: true, Tier4Covered: true},
		{ID: 9, Name: "weapons/*.lua Dual-Loader", Requirement: "ORIGINAL_REQUEST R3 / PROJECT #9", Tier1Target: 5, Tier2Target: 5, Tier3Covered: true, Tier4Covered: true},
		{ID: 10, Name: "features/**/*.lua Dual-Loader", Requirement: "ORIGINAL_REQUEST R3 / PROJECT #10", Tier1Target: 5, Tier2Target: 5, Tier3Covered: true, Tier4Covered: true},
		{ID: 11, Name: "gamedata/sidedata.lua & CANBUILD Dual-Loader", Requirement: "ORIGINAL_REQUEST R3 / PROJECT #11", Tier1Target: 5, Tier2Target: 5, Tier3Covered: true, Tier4Covered: true},
		{ID: 12, Name: "gamedata/moveinfo.lua Dual-Loader", Requirement: "ORIGINAL_REQUEST R3 / PROJECT #12", Tier1Target: 5, Tier2Target: 5, Tier3Covered: true, Tier4Covered: true},
		{ID: 13, Name: "gamedata/sound.lua & allsound.lua Dual-Loader", Requirement: "ORIGINAL_REQUEST R3 / PROJECT #13", Tier1Target: 5, Tier2Target: 5, Tier3Covered: true, Tier4Covered: true},
		{ID: 14, Name: "download/*.lua Dual-Loader", Requirement: "ORIGINAL_REQUEST R3 / PROJECT #14", Tier1Target: 5, Tier2Target: 5, Tier3Covered: true, Tier4Covered: true},
		{ID: 15, Name: "ai/*.lua Classic AI Dual-Loader", Requirement: "ORIGINAL_REQUEST R3 / PROJECT #15", Tier1Target: 5, Tier2Target: 5, Tier3Covered: true, Tier4Covered: true},
		{ID: 16, Name: "Equal-Priority .lua > Legacy, sim_inputs & online_content", Requirement: "ORIGINAL_REQUEST R3 / PROJECT #16", Tier1Target: 5, Tier2Target: 5, Tier3Covered: true, Tier4Covered: true},
		{ID: 17, Name: "gamedata/modern_ai.lua & Catalog.ModernAI", Requirement: "ORIGINAL_REQUEST R4 / PROJECT #17", Tier1Target: 5, Tier2Target: 5, Tier3Covered: true, Tier4Covered: true},
		{ID: 18, Name: "ModernAI Precedence, Conditional Catalog.Hash & Sidecars", Requirement: "ORIGINAL_REQUEST R4 / PROJECT #18", Tier1Target: 5, Tier2Target: 5, Tier3Covered: true, Tier4Covered: true},
		{ID: 19, Name: "Content Converter CLI (cmd/nanolathe-convert)", Requirement: "ORIGINAL_REQUEST R5 / PROJECT #19", Tier1Target: 5, Tier2Target: 5, Tier3Covered: true, Tier4Covered: true},
		{ID: 20, Name: "Hot-Reload UX, Probes & Actionable Diagnostics", Requirement: "ORIGINAL_REQUEST R6 / PROJECT #20", Tier1Target: 5, Tier2Target: 5, Tier3Covered: true, Tier4Covered: true},
		{ID: 21, Name: "Design Docs & Unit Authoring Skill", Requirement: "ORIGINAL_REQUEST R6 / PROJECT #21", Tier1Target: 5, Tier2Target: 5, Tier3Covered: true, Tier4Covered: true},
	}
}
