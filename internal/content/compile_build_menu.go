// The build-menu catalog compiler.

package content

import (
	"fmt"
	"sort"
	"strconv"
	"strings"

	"github.com/nanolathe-gg/nanolathe/formats"
	"github.com/nanolathe-gg/nanolathe/formats/luadata"
	"github.com/nanolathe-gg/nanolathe/vfs"
)

// BuildMenuPage is one builder's ordered button list [02 "Build-menu catalog keys"].
//
// Per-unit numbered pages derive from `CANBUILD %s` sections holding numbered
// `canbuild%d` keys enumerated from 1 upward until the first absent key. Buttons are stored verbatim as
// authored; consumers compare case-insensitively via CanonicalKey.
type BuildMenuPage struct {
	DefinitionHeader
	Builder string   // the CANBUILD child-section name, verbatim
	Buttons []string // final authoritative products: base first, downloads appended [02 R-CAT-01 §8]
	// AuthoredButtons retains the complete resolved membership before the retail
	// download cutoff. Rules select it without mutating this immutable catalog.
	AuthoredButtons []string
	BaseButtonCount int // prefix authored by CANBUILD before download extension [02 R-CAT-01 §5,§8]
	// InstalledProducts are the products the builder's own numbered build
	// pages install, in page and gadget order (fillInstalledProducts). An
	// authored page may name a product its CANBUILD omits, and that button
	// builds it [07 §9]. Neither rule's membership reads this; the Modern
	// AI's candidates do (DESIGN_SESSIONS_AI_SAVE "Modern AI page products").
	InstalledProducts []string
}

// BaseButtons returns a copy of the CANBUILD-authored prefix. Generated pages
// use explicit DownloadMenuPlacement slots instead of slicing appended products.
func (p *BuildMenuPage) BaseButtons() []string {
	if p == nil || p.BaseButtonCount <= 0 || len(p.Buttons) == 0 {
		return nil
	}
	count := p.BaseButtonCount
	if count > len(p.Buttons) {
		count = len(p.Buttons)
	}
	return append([]string(nil), p.Buttons[:count]...)
}

// ButtonsSorted returns the button names in canonical order for hashing and
// tests (I1). The stored order stays authored order; the build UI owns layout.
func (p *BuildMenuPage) ButtonsSorted() []string {
	if p == nil || len(p.Buttons) == 0 {
		return nil
	}
	out := append([]string(nil), p.Buttons...)
	sort.Slice(out, func(i, j int) bool {
		li, lj := CanonicalKey(out[i]), CanonicalKey(out[j])
		if li != lj {
			return li < lj
		}
		return out[i] < out[j]
	})
	return out
}

// CompileBuildMenus compiles the [CANBUILD] pages of gamedata/sidedata.tdf
// [02 "Build-menu catalog keys"].
//
// Measured shape of the reference install: sidedata.tdf has exactly three
// top-level sections — SIDE0, SIDE1, CANBUILD — where CANBUILD holds one child
// section per builder (ARMCOM..CORGANT, 45 of them) each authoring numbered
// `canbuild%d = UNITNAME` keys. The first missing key terminates the list
// [02 R-CAT-01 §5].
//
// Note on the rest of the vocabulary: doc-02 also names MENU, UNITMENU,
// DOWNLOADMENU and BUTTON sections consumed while assembling build and order
// menus. None of them appears in sidedata.tdf (measured above); their wiring
// beyond presence is supported inference and belongs to phase 12's GUI
// compilation, not here.
func CompileBuildMenus(fs vfs.FSOps) (map[string]*BuildMenuPage, error) {
	if fs == nil {
		return nil, fmt.Errorf("content: nil VFS")
	}
	chosenPath, info, isLua, found := resolveDualFile(fs, "gamedata/sidedata.lua", "gamedata/sidedata.tdf")
	if !found {
		if _, err := fs.Stat("gamedata/sidedata.tdf"); err != nil {
			return nil, fmt.Errorf("content: gamedata/sidedata.tdf: %w", err)
		}
		return nil, fmt.Errorf("content: gamedata/sidedata.tdf: %w", vfs.ErrNotFound)
	}
	prov := ProvenanceFrom(info)
	pages := make(map[string]*BuildMenuPage)
	if isLua {
		root, err := evalLuaTable(fs, chosenPath, defaultLuaEvalOptions())
		if err != nil {
			return nil, err
		}
		if err := compileLuaCanBuild(fs, root, chosenPath, prov, pages); err != nil {
			return nil, err
		}
	} else {
		data, err := fs.ReadFileLimit(chosenPath, 1<<20)
		if err != nil {
			return nil, fmt.Errorf("content: gamedata/sidedata.tdf: %w", err)
		}
		doc, err := formats.ParseTDF(data)
		if err != nil {
			return nil, formats.WithTDFContext(fs, err, chosenPath)
		}
		compileCanBuild(doc.Root.Section("CANBUILD"), prov, pages)
	}
	// Faction declarations add their own builders' pages beside the base
	// game's (docs/DESIGN_MODS_MUTATORS.md §5.8).
	factions, err := DiscoverFactions(fs)
	if err != nil {
		return nil, err
	}
	for _, f := range factions {
		fpath, finfo, fLua, fFound := resolveDualFile(fs, f.Dir+"/"+factionSidesLua, f.Dir+"/"+factionSides)
		if !fFound {
			continue
		}
		fprov := ProvenanceFrom(finfo)
		own := make(map[string]*BuildMenuPage)
		if fLua {
			froot, err := evalLuaTable(fs, fpath, defaultLuaEvalOptions())
			if err != nil {
				return nil, err
			}
			if err := compileLuaCanBuild(fs, froot, fpath, fprov, own); err != nil {
				return nil, err
			}
		} else {
			fdoc, tdProv, ok, err := factionFragment(fs, f, factionSides, 1<<20)
			if err != nil {
				return nil, err
			}
			if !ok {
				continue
			}
			fprov = tdProv
			compileCanBuild(fdoc.Root.Section("CANBUILD"), fprov, own)
		}
		for _, key := range sortedBuildMenuKeys(own) {
			if prior, exists := pages[key]; exists {
				return nil, factionDuplicate("build menu", own[key].Builder, fprov.LogicalPath, prior.Provenance)
			}
			pages[key] = own[key]
		}
	}
	return pages, nil
}

func compileLuaCanBuild(fs vfs.FSOps, root *luadata.Table, logicalPath string, prov Provenance, pages map[string]*BuildMenuPage) error {
	cbEntry, ok := lookupLuaField(root, "canbuild")
	if !ok || cbEntry.Value.IsNil() {
		return nil
	}
	cbTbl, isTbl := cbEntry.Value.AsTable()
	if !isTbl {
		return luaTableContext(fs, root, &luadata.Error{
			Kind:        luadata.ErrType,
			LogicalPath: logicalPath,
			Line:        cbEntry.Line,
			Column:      cbEntry.Column,
			Msg:         fmt.Sprintf("field %q must be a table, got %s", "canbuild", cbEntry.Value.Kind()),
		}, logicalPath)
	}
	for _, e := range cbTbl.Entries() {
		if e.Value.IsNil() {
			continue
		}
		name := trimTDFSemantic(e.Key.String())
		if e.Key.Kind() != luadata.KindString || name == "" {
			continue
		}
		btnTbl, isTbl := e.Value.AsTable()
		if !isTbl {
			return luaTableContext(fs, cbTbl, &luadata.Error{
				Kind:        luadata.ErrType,
				LogicalPath: logicalPath,
				Line:        e.Line,
				Column:      e.Column,
				Msg:         fmt.Sprintf("canbuild[%q] must be a table, got %s", name, e.Value.Kind()),
			}, logicalPath)
		}
		page := &BuildMenuPage{
			DefinitionHeader: DefinitionHeader{
				CanonicalKey: CanonicalKey(name),
				Provenance:   prov,
			},
			Builder: name,
		}
		for _, item := range btnTbl.IPairs() {
			btn, isStr := item.Value.AsString()
			if !isStr {
				return luaTableContext(fs, btnTbl, &luadata.Error{
					Kind:        luadata.ErrType,
					LogicalPath: logicalPath,
					Line:        item.Line,
					Column:      item.Column,
					Msg:         fmt.Sprintf("canbuild[%q] item #%s must be a string, got %s", name, item.Key.String(), item.Value.Kind()),
				}, logicalPath)
			}
			if trimTDFSemantic(btn) == "" {
				continue
			}
			page.Buttons = append(page.Buttons, btn)
		}
		page.BaseButtonCount = len(page.Buttons)
		hashBuildMenu(page)
		pages[page.CanonicalKey] = page
	}
	return nil
}

// compileCanBuild compiles the builder pages of one [CANBUILD] section into
// pages; a nil section adds none.
func compileCanBuild(canbuild *formats.Section, prov Provenance, pages map[string]*BuildMenuPage) {
	if canbuild == nil {
		return
	}
	for _, builder := range canbuild.Sections() {
		name := trimTDFSemantic(builder.OriginalName)
		if name == "" {
			continue
		}
		page := &BuildMenuPage{
			DefinitionHeader: DefinitionHeader{
				CanonicalKey: CanonicalKey(name),
				Provenance:   prov,
			},
			Builder: name,
		}
		// Retail requests successive keys, ending at the first absent one.
		// It never parses a highest suffix from the authored key names
		// [02 R-CAT-01 §5].
		for i := 1; ; i++ {
			button, ok := builder.StringValue(fmt.Sprintf("canbuild%d", i), "")
			if !ok {
				break
			}
			if trimTDFSemantic(button) == "" {
				continue // An empty name resolves to no unit; a later key can exist.
			}
			page.Buttons = append(page.Buttons, button)
		}
		page.BaseButtonCount = len(page.Buttons)
		hashBuildMenu(page)
		pages[page.CanonicalKey] = page
	}
}

func hashBuildMenu(page *BuildMenuPage) {
	if page == nil {
		return
	}
	var b strings.Builder
	fmt.Fprintf(&b, "%s|%s|base=%d|", page.CanonicalKey, page.Builder, page.BaseButtonCount)
	for _, btn := range page.ButtonsSorted() {
		fmt.Fprintf(&b, "%s|", btn)
	}
	page.Hash = HashDefinition([]byte(b.String()))
}

func sortedBuildMenuKeys(pages map[string]*BuildMenuPage) []string {
	keys := make([]string, 0, len(pages))
	for key := range pages {
		keys = append(keys, key)
	}
	sort.Strings(keys)
	return keys
}

// productGadgetAttr is the `commonattribs` bit that marks a build page's
// product slot; the generated-page patch sets it on every slot it installs
// [07 §9].
const productGadgetAttr = 4

// fillInstalledProducts records, for each builder menu, the products its
// authored numbered build pages install: in `guis/<n>1.GUI`, `guis/<n>2.GUI`,
// … up to the first missing page (fillUnitRecordBuildPages' probe), every
// button gadget carrying the product-slot attribute whose name resolves to a
// definition. A download record that patches a slot of an authored page
// replaces that gadget's name, so the slot it names is skipped; its product
// is already in the menu's download membership [07 §9]. Page 0 is the orders
// state and installs none. A page that does not parse installs nothing here.
func fillInstalledProducts(fs vfs.FSOps, units map[string]*UnitDef, menus map[string]*BuildMenuPage, placements []DownloadMenuPlacement) {
	if fs == nil || len(units) == 0 || len(menus) == 0 {
		return
	}
	type slot struct {
		page, gadget int
	}
	for _, key := range sortedBuildMenuKeys(menus) {
		menu, def := menus[key], units[key]
		if menu == nil || def == nil {
			continue
		}
		patched := map[slot]bool{}
		for _, p := range placements {
			if p.BuilderResolved && p.ProductResolved && CanonicalKey(p.Builder) == key {
				patched[slot{p.VisiblePage(), int(p.Button) + 4}] = true
			}
		}
		name := CanonicalKey(def.UnitName)
		if dot := strings.LastIndexByte(name, '.'); dot >= 0 {
			name = name[:dot]
		}
		for page := 1; ; page++ {
			path := "guis/" + name + strconv.Itoa(page) + ".gui"
			if info, err := fs.Stat(path); err != nil || info.Size <= 0 {
				break
			}
			data, err := fs.ReadFileLimit(path, 1<<20)
			if err != nil {
				continue
			}
			gui, err := formats.LoadGUI(data)
			if err != nil {
				continue
			}
			for i, g := range gui.Gadgets {
				if !g.HasCommon || g.Common.ID&0xFF != 1 || g.Common.CommonAttributes&productGadgetAttr == 0 || patched[slot{page, i}] {
					continue
				}
				if product := units[CanonicalKey(g.Common.Name)]; product != nil {
					menu.InstalledProducts = append(menu.InstalledProducts, product.UnitName)
				}
			}
		}
	}
}
