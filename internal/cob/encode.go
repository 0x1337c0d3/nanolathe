package cob

import (
	"encoding/binary"
	"fmt"
	"strings"
)

// Encode packs p into canonical 44-byte header COB v4 bytes (TrailingRecordCount = 0)
// such that cob.Load(encoded) yields identical Code, Pieces, Statics, Scripts,
// ScriptsByID, ScriptNames(), buildAnimation, and SourceChecksum = ContentChecksum(encoded).
func Encode(p *Program) ([]byte, error) {
	if p == nil {
		return nil, fmt.Errorf("cob: encode: nil program")
	}
	if err := ValidateProgram(p); err != nil {
		return nil, err
	}
	names := p.ScriptNames()
	if len(names) != len(p.ScriptsByID) {
		return nil, fmt.Errorf("cob: encode: script names count %d != ScriptsByID count %d", len(names), len(p.ScriptsByID))
	}
	if len(names) > 1<<28 || len(p.Pieces) > 1<<28 || len(p.Code) > 1<<28 {
		return nil, fmt.Errorf("cob: encode: implausibly large counts scripts=%d pieces=%d codeLen=%d", len(names), len(p.Pieces), len(p.Code))
	}
	for i, name := range names {
		if name == "" {
			return nil, fmt.Errorf("cob: encode: script %d has empty name", i)
		}
		if strings.IndexByte(name, 0) >= 0 {
			return nil, fmt.Errorf("cob: encode: script %d name %q contains NUL byte", i, name)
		}
	}
	for i, name := range p.Pieces {
		if name == "" {
			return nil, fmt.Errorf("cob: encode: piece %d has empty name", i)
		}
		if strings.IndexByte(name, 0) >= 0 {
			return nil, fmt.Errorf("cob: encode: piece %d name %q contains NUL byte", i, name)
		}
	}
	codeLen := len(p.Code)
	for i, idx := range p.ScriptsByID {
		if codeLen == 0 {
			if idx != 0 {
				return nil, fmt.Errorf("cob: encode: script %d code index %d with empty code section", i, idx)
			}
		} else if idx < 0 || idx >= codeLen {
			return nil, fmt.Errorf("cob: encode: script %d code index %d out of bounds (codeLen %d)", i, idx, codeLen)
		}
	}

	const headerSize = 44
	nScripts := len(names)
	nPieces := len(p.Pieces)

	offCode := uint32(headerSize)
	offScriptCodeIndex := offCode + uint32(codeLen*4)
	offScriptNameOff := offScriptCodeIndex + uint32(nScripts*4)
	offPieceNameOff := offScriptNameOff + uint32(nScripts*4)
	strStart := offPieceNameOff + uint32(nPieces*4)

	strBytes := 0
	for _, s := range names {
		strBytes += len(s) + 1
	}
	for _, s := range p.Pieces {
		strBytes += len(s) + 1
	}

	offTrailing := uint32(0)
	if strBytes > 0 {
		offTrailing = strStart
	}

	totalSize := int(strStart) + strBytes
	out := make([]byte, totalSize)

	binary.LittleEndian.PutUint32(out[0x00:], 4) // VersionSignature
	binary.LittleEndian.PutUint32(out[0x04:], uint32(nScripts))
	binary.LittleEndian.PutUint32(out[0x08:], uint32(nPieces))
	binary.LittleEndian.PutUint32(out[0x0C:], uint32(codeLen))
	binary.LittleEndian.PutUint32(out[0x10:], uint32(p.Statics))
	binary.LittleEndian.PutUint32(out[0x14:], 0) // TrailingRecordCount
	binary.LittleEndian.PutUint32(out[0x18:], offScriptCodeIndex)
	binary.LittleEndian.PutUint32(out[0x1C:], offScriptNameOff)
	binary.LittleEndian.PutUint32(out[0x20:], offPieceNameOff)
	binary.LittleEndian.PutUint32(out[0x24:], offCode)
	binary.LittleEndian.PutUint32(out[0x28:], offTrailing)

	for i, word := range p.Code {
		binary.LittleEndian.PutUint32(out[int(offCode)+i*4:], word)
	}
	for i, idx := range p.ScriptsByID {
		binary.LittleEndian.PutUint32(out[int(offScriptCodeIndex)+i*4:], uint32(idx))
	}

	cursor := strStart
	for i, s := range names {
		binary.LittleEndian.PutUint32(out[int(offScriptNameOff)+i*4:], cursor)
		copy(out[cursor:], s)
		out[int(cursor)+len(s)] = 0
		cursor += uint32(len(s) + 1)
	}
	for i, s := range p.Pieces {
		binary.LittleEndian.PutUint32(out[int(offPieceNameOff)+i*4:], cursor)
		copy(out[cursor:], s)
		out[int(cursor)+len(s)] = 0
		cursor += uint32(len(s) + 1)
	}

	return out, nil
}
