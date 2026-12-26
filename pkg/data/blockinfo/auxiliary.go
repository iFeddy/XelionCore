package blockinfo

import (
	"encoding/binary"
	"fmt"
	"io"
	"os"
)

// ArenaAttribute representa matrices zonales de atributos de arena cargadas desde archivos .shab y .shad
// (ej. KDArena.shab, UrgDragon.shad).
type ArenaAttribute struct {
	RowBytes    uint32
	HeightTiles uint32
	WidthTiles  uint32
	Data        []byte
}

// LoadArenaAttribute lee archivos .shab o .shad.
func LoadArenaAttribute(r io.Reader) (*ArenaAttribute, error) {
	var header [8]byte
	if _, err := io.ReadFull(r, header[:]); err != nil {
		return nil, fmt.Errorf("error leyendo cabecera arena attribute: %w", err)
	}

	rowBytes := binary.LittleEndian.Uint32(header[0:4])
	heightTiles := binary.LittleEndian.Uint32(header[4:8])
	widthTiles := rowBytes * 8

	totalBytes := int(rowBytes * heightTiles)
	data := make([]byte, totalBytes)
	if _, err := io.ReadFull(r, data); err != nil {
		return nil, fmt.Errorf("error leyendo payload arena attribute (%d bytes): %w", totalBytes, err)
	}

	return &ArenaAttribute{
		RowBytes:    rowBytes,
		HeightTiles: heightTiles,
		WidthTiles:  widthTiles,
		Data:        data,
	}, nil
}

// LoadArenaAttributeFile lee un archivo .shab o .shad desde disco.
func LoadArenaAttributeFile(path string) (*ArenaAttribute, error) {
	f, err := os.Open(path)
	if err != nil {
		return nil, err
	}
	defer f.Close()
	return LoadArenaAttribute(f)
}

// IsBlocked verifica si una celda de la arena tiene el bit de atributo activado.
func (aa *ArenaAttribute) IsBlocked(tileX, tileY uint32) bool {
	if aa == nil || len(aa.Data) == 0 {
		return false
	}
	if tileX >= aa.WidthTiles || tileY >= aa.HeightTiles {
		return true
	}
	byteIdx := tileY*aa.RowBytes + (tileX / 8)
	if int(byteIdx) >= len(aa.Data) {
		return true
	}
	bit := tileX & 7
	return (aa.Data[byteIdx] & (1 << bit)) != 0
}

// IsAttackBlocked traza línea de visión de ataque (Bresenham) exclusivamente sobre el bitmap .shab.
func (aa *ArenaAttribute) IsAttackBlocked(x0, y0, x1, y1 uint32) bool {
	if aa == nil || len(aa.Data) == 0 {
		return false
	}
	if x0 >= aa.WidthTiles || y0 >= aa.HeightTiles || x1 >= aa.WidthTiles || y1 >= aa.HeightTiles {
		return true
	}
	if aa.IsBlocked(x0, y0) || aa.IsBlocked(x1, y1) {
		// Paridad mbi_IsAttackBlock: comprobar si el tile destino o trayectoria está bloqueado en .shab
		if aa.IsBlocked(x1, y1) {
			return true
		}
	}

	dx := int(x1) - int(x0)
	dy := int(y1) - int(y0)
	sx := 1
	if dx < 0 {
		sx = -1
		dx = -dx
	}
	sy := 1
	if dy < 0 {
		sy = -1
		dy = -dy
	}

	err := dx - dy
	curX := int(x0)
	curY := int(y0)

	for {
		if (uint32(curX) != x0 || uint32(curY) != y0) && (uint32(curX) != x1 || uint32(curY) != y1) {
			if aa.IsBlocked(uint32(curX), uint32(curY)) {
				return true
			}
		}
		if curX == int(x1) && curY == int(y1) {
			break
		}
		e2 := 2 * err
		if e2 > -dy {
			err -= dy
			curX += sx
		}
		if e2 < dx {
			err += dx
			curY += sy
		}
	}
	return false
}

// IsWorldAttackBlocked consulta la trayectoria de ataque en coordenadas de mundo sobre .shab.
func (aa *ArenaAttribute) IsWorldAttackBlocked(wx0, wy0, wx1, wy1 float64) bool {
	if aa == nil || len(aa.Data) == 0 {
		return false
	}
	tx0, ty0 := WorldToTile(wx0, wy0)
	tx1, ty1 := WorldToTile(wx1, wy1)
	return aa.IsAttackBlocked(tx0, ty0, tx1, ty1)
}

// LoadBDTFile lee tablas binarias de detalle de bloques y estructuras (.bdt).
func LoadBDTFile(path string) ([]byte, error) {
	return os.ReadFile(path)
}

// LoadSHMDFile lee descriptores de escena (.shmd).
func LoadSHMDFile(path string) (string, error) {
	data, err := os.ReadFile(path)
	if err != nil {
		return "", err
	}
	return string(data), nil
}

