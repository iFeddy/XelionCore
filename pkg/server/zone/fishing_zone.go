package zone

import (
	"encoding/binary"
	"encoding/json"
	"math"
	"strings"
	"time"

	"github.com/iFeddy/XelionCore/pkg/network"
	"github.com/iFeddy/XelionCore/pkg/protocol"
)

const (
	// XelionCore custom S2C opcode (dept 63, cmd 9): alerta/modal UI al clickear agua pura.
	xelionFishingZoneAlertOpCode uint16 = (63 << 10) | 9 // 0xFC09 (S2C)
	// XelionCore custom C2S opcode (dept 63, cmd 10): ray-probe 3D de click izquierdo (14 float32 = 56 bytes).
	xelionFishingClickProbeOpCode uint16 = (63 << 10) | 10 // 0xFC0A (C2S)
)

type xelionFishingZoneAlertPayload struct {
	SpotID   string  `json:"spotId"`
	SpotName string  `json:"spotName"`
	Map      string  `json:"map"`
	ClickX   int32   `json:"clickX"`
	ClickY   int32   `json:"clickY"`
	WaterZ   float64 `json:"waterZ"`
	HitWater bool    `json:"hitWater"`
	HitShore bool    `json:"hitShore"`
	Ts       int64   `json:"ts"`
}

// handleXelionFishingClickProbe recibe el click 3D del cliente (sx, sy + filas 0, 1 y 3 de
// NiCamera::m_aafWorldToCam), intersecta el rayo exacto con el plano Z = spot.WaterZ y solo
// responde 0xFC09 si el punto (hitX, hitY) cae sobre una celda de agua pura (sin puentes/tierra).
func (h *Handler) handleXelionFishingClickProbe(client *network.Client, pkt *protocol.Packet) {
	if h == nil || h.dataStore == nil || h.dataStore.FishingStore == nil || pkt == nil {
		return
	}
	if !h.dataStore.FishingStore.Config.Enabled || !h.dataStore.FishingStore.Config.WaterClickModal {
		return
	}
	player, ok := h.getPlayer(client)
	if !ok || player == nil || player.Client == nil || player.CurrentMap == nil {
		return
	}

	raw, err := pkt.Reader.ReadBytes(56)
	if err != nil || len(raw) < 56 {
		return
	}
	f := func(i int) float64 {
		return float64(math.Float32frombits(binary.LittleEndian.Uint32(raw[i*4 : i*4+4])))
	}
	sx, sy := f(0), f(1)
	r0x, r0y, r0z, r0w := f(2), f(3), f(4), f(5)
	r1x, r1y, r1z, r1w := f(6), f(7), f(8), f(9)
	r3x, r3y, r3z, r3w := f(10), f(11), f(12), f(13)

	mapName := strings.TrimSpace(player.CurrentMap.BaseMapID)
	if mapName == "" {
		mapName = strings.TrimSpace(player.CurrentMap.Name)
	}
	spots := h.dataStore.FishingStore.SpotsForMap(mapName)
	if len(spots) == 0 {
		return
	}

	// Sistema lineal 2x2 exacto invirtiendo NiCamera::WorldPtToScreenPt3 sobre Z = spot.WaterZ:
	//   (r0x - sx*r3x)*X + (r0y - sx*r3y)*Y = -(r0z - sx*r3z)*Z - (r0w - sx*r3w)
	//   (r1x - sy*r3x)*X + (r1y - sy*r3y)*Y = -(r1z - sy*r3z)*Z - (r1w - sy*r3w)
	a11 := r0x - sx*r3x
	a12 := r0y - sx*r3y
	a21 := r1x - sy*r3x
	a22 := r1y - sy*r3y
	det := a11*a22 - a12*a21
	if math.Abs(det) < 1e-8 {
		return
	}

	for _, spot := range spots {
		if spot == nil || !spot.Enabled {
			continue
		}
		wz := spot.WaterZ
		b1 := -(r0z-sx*r3z)*wz - (r0w - sx*r3w)
		b2 := -(r1z-sy*r3z)*wz - (r1w - sy*r3w)

		hitX := (b1*a22 - a12*b2) / det
		hitY := (a11*b2 - b1*a21) / det
		if math.IsNaN(hitX) || math.IsNaN(hitY) || math.IsInf(hitX, 0) || math.IsInf(hitY, 0) {
			continue
		}

		// Verificar que el punto esté delante de la cámara y a distancia razonable (no en el horizonte).
		wClip := r3x*hitX + r3y*hitY + r3z*wz + r3w
		if wClip <= 10.0 || wClip > 5000.0 {
			continue
		}

		if !spot.ContainsPureWater(hitX, hitY) {
			continue
		}

		payload := xelionFishingZoneAlertPayload{
			SpotID:   spot.ID,
			SpotName: spot.Name,
			Map:      mapName,
			ClickX:   int32(math.Round(hitX)),
			ClickY:   int32(math.Round(hitY)),
			WaterZ:   wz,
			HitWater: true,
			HitShore: false,
			Ts:       time.Now().UnixMilli(),
		}
		out, err := json.Marshal(payload)
		if err != nil {
			return
		}
		pw := protocol.NewPacketWriter(xelionFishingZoneAlertOpCode)
		pw.WriteBytes(out)
		_ = player.Client.SendPacket(pw)
		return
	}
}
