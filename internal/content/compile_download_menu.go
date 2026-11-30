// The download-menu placement compiler.

package content

import (
	"errors"
	"fmt"
	"sort"

	"github.com/nanolathe-gg/nanolathe/formats"
	"github.com/nanolathe-gg/nanolathe/formats/luadata"
	"github.com/nanolathe-gg/nanolathe/vfs"
)

// DownloadMenuPlacement is one safely represented download-menu item in
// deterministic union-enumeration and section order [02 R-CAT-01 §8].
// Builder and Product retain bounded authored names and report independently
// whether they resolved. Menu and Button retain the authored bytes; Button is
// a slot, so sparse generated pages stay sparse.
//
// Retail MENU is one greater than the visible build-page number: MENU=2 is
// visible page 1, MENU=3 is visible page 2 [fmt tdf][07 R-HUD-03 §6].
type DownloadMenuPlacement struct {
	Builder         string
	Menu            uint8
	Button          uint8
	Product         string
	BuilderResolved bool
	ProductResolved bool
	Provenance      Provenance
	FileOrder       int
	ItemOrder       int
}

// VisiblePage converts the authored MENU byte to the builder's visible page
// number [fmt tdf][07 R-HUD-03 §6]. Malformed MENU=0 consequently returns
// -1; the catalog preserves that authored byte rather than inventing a page.
func (p DownloadMenuPlacement) VisiblePage() int { return int(p.Menu) - 1 }

// CompileDownloadMenus union-enumerates download/*.tdf and retains every safely
// representable item [02 R-CAT-01 §8]. Resolution flags keep its three
// independent passes distinct: a builder-only resolution raises page count, a
// product-only resolution can participate in first-item enforcement, and both
// are required to append a product. An absent string is represented as empty;
// retail's allocator residue has no meaningful safe Go equivalent.
func CompileDownloadMenus(fs vfs.FSOps, units map[string]*UnitDef) ([]DownloadMenuPlacement, error) {
	if fs == nil {
		return nil, fmt.Errorf("content: nil VFS")
	}
	var entries []vfs.EntryInfo
	var err error
	if ordered, ok := fs.(interface {
		RetailReadDir(string) ([]vfs.EntryInfo, error)
	}); ok {
		entries, err = ordered.RetailReadDir("download")
	} else {
		// Synthetic FSOps may not expose the concrete retail enumerator. Their
		// supplied order is already their enumeration contract; preserve it.
		entries, err = fs.ReadDir("download")
	}
	if err != nil {
		if errors.Is(err, vfs.ErrNotFound) {
			// An install without the optional family has no placements.
			return nil, nil
		}
		return nil, fmt.Errorf("content: download: %w", err)
	}
	selected := selectDualEntries(entries, ".tdf")
	type rawDownloadItem struct {
		builder string
		product string
		menu    uint8
		button  uint8
	}
	type parsedDownloadFile struct {
		origIdx   int
		mountRank int
		src       vfs.Provenance
		prov      Provenance
		hasOrder  bool
		order     int32
		items     []rawDownloadItem
	}
	files := make([]parsedDownloadFile, 0, len(selected))
	mountRank := 0
	for origIdx, entry := range selected {
		prov := ProvenanceFrom(entry)
		if origIdx > 0 {
			prev := files[origIdx-1]
			sameLayer := entry.Source.ProviderType == prev.src.ProviderType &&
				entry.Source.Priority == prev.src.Priority &&
				entry.Source.MountOrder == prev.src.MountOrder &&
				(entry.Source.ProviderType == "directory" && entry.Source.MountRoot == prev.src.MountRoot ||
					entry.Source.ProviderType != "directory" && prov.ProviderID == prev.prov.ProviderID)
			if !sameLayer {
				mountRank++
			}
		}
		pf := parsedDownloadFile{
			origIdx:   origIdx,
			mountRank: mountRank,
			src:       entry.Source,
			prov:      prov,
		}
		if isLuaPath(entry.Path) {
			root, err := evalLuaTable(fs, entry.Path, defaultLuaEvalOptions())
			if err != nil {
				return nil, err
			}
			if oEntry, hasOrd := lookupLuaField(root, "order"); hasOrd && !oEntry.Value.IsNil() {
				pf.hasOrder = true
				pf.order = luaInt32(root, "order", 0)
			}
			menusTbl := root
			if mEntry, ok := lookupLuaField(root, "menus"); ok {
				if mEntry.Value.IsNil() {
					menusTbl = nil
				} else {
					tbl, isTbl := mEntry.Value.AsTable()
					if !isTbl {
						return nil, luaTableContext(fs, root, &luadata.Error{
							Kind:        luadata.ErrType,
							LogicalPath: entry.Path,
							Line:        mEntry.Line,
							Column:      mEntry.Column,
							Msg:         fmt.Sprintf("field %q must be a table, got %s", "menus", mEntry.Value.Kind()),
						}, entry.Path)
					}
					menusTbl = tbl
				}
			} else if root.Len() == 0 {
				menusTbl = nil
			}
			if menusTbl != nil {
				for _, e := range menusTbl.IPairs() {
					itemTbl, isTbl := e.Value.AsTable()
					if !isTbl {
						return nil, luaTableContext(fs, menusTbl, &luadata.Error{
							Kind:        luadata.ErrType,
							LogicalPath: entry.Path,
							Line:        e.Line,
							Column:      e.Column,
							Msg:         fmt.Sprintf("download menu entry must be a table, got %s", e.Value.Kind()),
						}, entry.Path)
					}
					builderName, ok := luaString(itemTbl, "builder", "")
					if !ok {
						builderName, _ = luaString(itemTbl, "unitmenu", "")
					}
					productName, ok := luaString(itemTbl, "unit", "")
					if !ok {
						productName, _ = luaString(itemTbl, "unitname", "")
					}
					var menuByte uint8
					if _, hasMenu := lookupLuaField(itemTbl, "menu"); hasMenu {
						menuByte = uint8(luaInt32(itemTbl, "menu", 0))
					} else if _, hasPage := lookupLuaField(itemTbl, "page"); hasPage {
						menuByte = uint8(luaInt32(itemTbl, "page", 0) + 1)
					}
					buttonByte := uint8(luaInt32(itemTbl, "button", 0))
					pf.items = append(pf.items, rawDownloadItem{
						builder: builderName,
						product: productName,
						menu:    menuByte,
						button:  buttonByte,
					})
				}
			}
			files = append(files, pf)
			continue
		}

		data, readErr := fs.ReadFileLimit(entry.Path, 1<<20)
		if readErr != nil {
			return nil, fmt.Errorf("content: %s: %w", entry.Path, readErr)
		}
		doc, parseErr := formats.ParseTDF(data)
		if parseErr != nil {
			return nil, formats.WithTDFContext(fs, parseErr, entry.Path)
		}
		for _, section := range doc.Root.Sections() {
			builderName, _ := section.StringValue("UNITMENU", "")
			productName, _ := section.StringValue("UNITNAME", "")
			menuByte := uint8(section.IntValue("MENU", 0))
			buttonByte := uint8(section.IntValue("BUTTON", 0))
			pf.items = append(pf.items, rawDownloadItem{
				builder: builderName,
				product: productName,
				menu:    menuByte,
				button:  buttonByte,
			})
		}
		files = append(files, pf)
	}

	sort.SliceStable(files, func(i, j int) bool {
		a, b := files[i], files[j]
		if a.mountRank != b.mountRank {
			return a.mountRank < b.mountRank
		}
		if a.hasOrder != b.hasOrder {
			return a.hasOrder
		}
		if a.hasOrder && a.order != b.order {
			return a.order < b.order
		}
		return a.origIdx < b.origIdx
	})

	placements := make([]DownloadMenuPlacement, 0, len(files))
	for fileOrder, pf := range files {
		for itemOrder, item := range pf.items {
			builderName := boundedString(trimTDFSemantic(item.builder), 31)
			productName := boundedString(trimTDFSemantic(item.product), 31)
			builder := units[CanonicalKey(builderName)]
			product := units[CanonicalKey(productName)]
			if builder != nil {
				builderName = builder.UnitName
			}
			if product != nil {
				productName = product.UnitName
			}
			placements = append(placements, DownloadMenuPlacement{
				Builder:         builderName,
				Menu:            item.menu,
				Button:          item.button,
				Product:         productName,
				BuilderResolved: builder != nil,
				ProductResolved: product != nil,
				Provenance:      pf.prov,
				FileOrder:       fileOrder,
				ItemOrder:       itemOrder,
			})
		}
	}
	return placements, nil
}

// ApplyDownloadMenus raises page counts and appends resolved products to each
// builder's authoritative product list in placement order [02 R-CAT-01 §8].
// Retail attempts the append while the prior count is at most 30. A Go slice
// safely retains that possible 31st logical entry without reproducing the
// adjacent-memory overwrite of retail's 60-byte allocation.
func ApplyDownloadMenus(units map[string]*UnitDef, menus map[string]*BuildMenuPage, placements []DownloadMenuPlacement) []string {
	return applyDownloadRecordMenus(unitMapRecords(units), units, menus, placements)
}

func applyDownloadRecordMenus(records []*UnitDef, units map[string]*UnitDef, menus map[string]*BuildMenuPage, placements []DownloadMenuPlacement) []string {
	if len(units) == 0 {
		return nil
	}
	if menus != nil {
		ensureBuilderMenus(units, menus)
		for _, key := range sortedBuildMenuKeys(menus) {
			menu := menus[key]
			if menu != nil {
				menu.AuthoredButtons = append([]string(nil), menu.Buttons...)
			}
		}
	}
	var firstProducts []string
	for _, placement := range placements {
		// A faction declaration's entries are no download record, so they
		// take no part in the first-item enforcement (§5.8).
		if placement.ItemOrder == 0 && placement.ProductResolved && !inFactionDeclaration(placement.Provenance) {
			firstProducts = append(firstProducts, placement.Product)
		}
		if !placement.BuilderResolved {
			continue
		}
		builder := units[CanonicalKey(placement.Builder)]
		if builder == nil {
			continue
		}
		// UNITMENU resolves once to the first matching catalog index; later
		// equal-name records do not receive this page raise [02 R-CAT-01 §8].
		if int32(placement.Menu) > builder.BuildPageCount {
			builder.BuildPageCount = int32(placement.Menu)
		}
		menu := menus[builder.CanonicalKey]
		if !placement.ProductResolved || !builder.Builder || menu == nil {
			continue
		}
		// Preserve authored order and repetitions, including MENU=0 records.
		// Modern construction admission can use these without guessing patch
		// semantics; Strict retains the established cutoff [02 R-CAT-01 §8].
		menu.AuthoredButtons = append(menu.AuthoredButtons, placement.Product)
		if len(menu.Buttons) <= 30 {
			menu.Buttons = append(menu.Buttons, placement.Product)
		}
	}
	if menus != nil {
		for _, key := range sortedBuildMenuKeys(menus) {
			hashBuildMenu(menus[key])
		}
	}
	return enforceDownloadableRecords(records, firstProducts)
}

func ensureBuilderMenus(units map[string]*UnitDef, menus map[string]*BuildMenuPage) {
	keys := make([]string, 0, len(units))
	for key := range units {
		keys = append(keys, key)
	}
	sort.Strings(keys)
	for _, key := range keys {
		u := units[key]
		if u == nil || !u.Builder || menus[key] != nil {
			continue
		}
		menus[key] = &BuildMenuPage{
			DefinitionHeader: DefinitionHeader{CanonicalKey: key, Provenance: u.Provenance},
			Builder:          u.UnitName,
		}
	}
}
