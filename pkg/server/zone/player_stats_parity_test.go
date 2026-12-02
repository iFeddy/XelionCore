package zone

import (
	"encoding/binary"
	"path/filepath"
	"testing"
	"time"

	"github.com/iFeddy/XelionCore/pkg/data/classparam"
	"github.com/iFeddy/XelionCore/pkg/data/item"
	"github.com/iFeddy/XelionCore/pkg/database"
	"github.com/iFeddy/XelionCore/pkg/network"
	"github.com/iFeddy/XelionCore/pkg/protocol"
)

// TestPlayerStatsParity_ParameterContainerAndSerialization valida la paridad de ShinePlayer con Zone.exe:
//   - Parameter::Container::c_MakeTotal (0x004C9A40)
//   - ShinePlayer::so_RecalcEquipParam (0x004CAB70): ItemInfo + UpgradeInfo (0x004CB2CF) + ItemOptions (0x004CA9E0)
//   - ShineMobileObject::so_RecalcAbstateParam (0x004CBE50): preservación de buffs en 0x1035 y 0x1802
//   - ShinePlayer::so_fill_CHAR_PARAMETER_DATA (0x005A2E00): serialización de Str..Men, WC..MB (MH/MB), MaxHP/MaxSP
func TestPlayerStatsParity_ParameterContainerAndSerialization(t *testing.T) {
	dataDir := filepath.Join("..", "..", "..", "data")
	ds, err := LoadAllData(dataDir)
	if err != nil {
		t.Fatalf("LoadAllData failed: %v", err)
	}

	// Buscar un arma con BasicUpInx > 0 en ItemInfo.shn que exista en UpgradeInfo.shn
	var upgWeapon *item.ItemInfo
	var upgBonusVal uint32
	var upgFactor int
	upTbl := ds.GetSHN("UpgradeInfo")
	if upTbl == nil {
		t.Fatalf("UpgradeInfo.shn not loaded")
	}
	for id := uint16(1); id < 20000; id++ {
		info, ok := ds.ItemStore.GetItemInfo(id)
		if !ok || info == nil || info.BasicUpInx == 0 || info.MaxWC == 0 {
			continue
		}
		row := upTbl.FindRowInt("ID", int64(info.BasicUpInx))
		if row == nil || row.ColumnCount() < 6 {
			continue
		}
		f := row.GetInt("UpFactor")
		val := uint32(row.GetIntAt(5)) // +3 => colIdx = 2 + 3 = 5
		if (f == 1 || f == 6) && val > 0 {
			upgWeapon = info
			upgBonusVal = val
			upgFactor = f
			break
		}
	}
	if upgWeapon == nil {
		t.Fatalf("no weapon with BasicUpInx and UpFactor 1/6 found in ItemInfo.shn + UpgradeInfo.shn")
	}

	t.Run("BaseEquipUpgradeOptionsAndAbStatePreservedIn0x1802", func(t *testing.T) {
		p := &ZonePlayer{
			MapObjectID: 10001,
			Char: &database.Character{
				ID: 1,
				TCharacter: database.TCharacter{
					Strength:     10,
					Constitute:   5,
					Dexterity:    8,
					Intelligence: 4,
					MentalPower:  6,
				},
			},
			Str: 10, End: 5, Dex: 8, Int: 4, Spr: 6,
			LevelParam: classparam.LevelParam{
				Strength:     20,
				Constitution: 15,
				Dexterity:    12,
				Intelligence: 10,
				MentalPower:  10,
				MaxHP:        300,
				MaxSP:        150,
			},
		}

		eqItem := &database.Item{
			ItemKey:     5001,
			StorageType: 8,
			Storage:     int16(Slot_Weapon),
			ItemID:      upgWeapon.ID,
			Flags:       1,
		}
		opts := map[int64]map[int16]int64{
			5001: {
				iotUpgradeGrade:        3,                     // +3 upgrade
				iotRandomOptSlotBase:   (int64(0) << 16) | 7,  // +7 STR
				iotRandomOptSlotBase + 1: (int64(11) << 16) | 15, // +15 MH
				iotRandomOptSlotBase + 2: (int64(12) << 16) | 12, // +12 MB
				iotRandomOptSlotBase + 3: (int64(13) << 16) | 120, // +120 MaxHP
				iotRandomOptSlotBase + 4: (int64(14) << 16) | 60,  // +60 MaxSP
			},
		}

		p.RecalculateEquipmentStatsWithDetails(ds.ItemStore, ds, []*database.Item{eqItem}, opts)

		wantMinWC := upgWeapon.MinWC + upgBonusVal
		wantMaxWC := upgWeapon.MaxWC + upgBonusVal
		if p.EquipMinWC != wantMinWC || p.EquipMaxWC != wantMaxWC {
			t.Fatalf("upgrade +3 (UpFactor=%d, bonus=%d): got WC=(%d,%d), want (%d,%d)",
				upgFactor, upgBonusVal, p.EquipMinWC, p.EquipMaxWC, wantMinWC, wantMaxWC)
		}
		if p.EquipStr != 7 || p.EquipMH != upgWeapon.HitRatePlus+15 || p.EquipMB != upgWeapon.EvaRatePlus+12 {
			t.Fatalf("item options mismatch: EquipStr=%d EquipMH=%d EquipMB=%d", p.EquipStr, p.EquipMH, p.EquipMB)
		}
		if p.EquipMaxHP != 120 || p.EquipMaxSP != 60 {
			t.Fatalf("item MaxHP/MaxSP options mismatch: EquipMaxHP=%d EquipMaxSP=%d", p.EquipMaxHP, p.EquipMaxSP)
		}

		// Aplicar buff AbState (+20 WC flat, +100 permille = +10%, +5 MH, +4 MB, +50 MaxHP)
		p.ActiveStates = map[uint16]*ActiveAbState{
			10: {
				WCMod:     20,
				WCRate:    100,
				MHMod:     5,
				MBMod:     4,
				MaxHPMod:  50,
				ExpiresAt: time.Now().Add(time.Minute),
			},
		}
		p.RecalculateAbStateStats()

		// Verificar serialización 0x1802 (WriteDetailedInfoExtra = 242 bytes exactos)
		ccLogin := &aoiCaptureConn{}
		cliLogin, _ := network.NewClient(ccLogin, nil)
		pw := protocol.NewPacketWriter(protocol.PROTO_NC_MAP_LOGIN_ACK)
		p.WriteDetailedInfoExtra(pw, false)
		_ = cliLogin.SendPacket(pw)
		pktsLogin := decodeCapturedPackets(t, ccLogin.buf.Bytes())
		if len(pktsLogin) != 1 || pktsLogin[0].OpCode != protocol.PROTO_NC_MAP_LOGIN_ACK {
			t.Fatalf("expected 1 PROTO_NC_MAP_LOGIN_ACK packet, got %d", len(pktsLogin))
		}
		payload := pktsLogin[0].Payload
		if len(payload) != 242 {
			t.Fatalf("WriteDetailedInfoExtra payload = %dB, want 242B", len(payload))
		}
		// Offsets dentro de payload (charhandle=2B, luego CHAR_PARAMETER_DATA @ +2):
		// +2+0x10 = Str.base, +2+0x14 = Str.change
		gotStrBase := binary.LittleEndian.Uint32(payload[2+0x10 : 2+0x14])
		gotStrChg := binary.LittleEndian.Uint32(payload[2+0x14 : 2+0x18])
		if gotStrBase != 20 || gotStrChg != 20+10+7 {
			t.Fatalf("0x1802 Str=(%d,%d), want (20,37)", gotStrBase, gotStrChg)
		}
		// WClow.change @ +2+0x44, WChigh.change @ +2+0x4C
		gotWCMin := binary.LittleEndian.Uint32(payload[2+0x44 : 2+0x48])
		gotWCMax := binary.LittleEndian.Uint32(payload[2+0x4C : 2+0x50])
		expWCMin := applyStatWithRate(wantMinWC, 20, 100)
		expWCMax := applyStatWithRate(wantMaxWC, 20, 100)
		if gotWCMin != expWCMin || gotWCMax != expWCMax {
			t.Fatalf("0x1802 WC=(%d,%d), want (%d,%d) [with AbState preserved]", gotWCMin, gotWCMax, expWCMin, expWCMax)
		}
		// MH.change @ +2+0x84, MB.change @ +2+0x8C
		gotMH := binary.LittleEndian.Uint32(payload[2+0x84 : 2+0x88])
		gotMB := binary.LittleEndian.Uint32(payload[2+0x8C : 2+0x90])
		if gotMH != p.EffectiveMH() || gotMB != p.EffectiveMB() {
			t.Fatalf("0x1802 MH=%d MB=%d, want MH=%d MB=%d", gotMH, gotMB, p.EffectiveMH(), p.EffectiveMB())
		}
		// MaxHP @ +2+0x90, MaxSP @ +2+0x94
		gotMaxHP := binary.LittleEndian.Uint32(payload[2+0x90 : 2+0x94])
		gotMaxSP := binary.LittleEndian.Uint32(payload[2+0x94 : 2+0x98])
		if gotMaxHP != p.EffectiveMaxHP() || gotMaxSP != p.EffectiveMaxSP() {
			t.Fatalf("0x1802 MaxHP=%d MaxSP=%d, want %d/%d", gotMaxHP, gotMaxSP, p.EffectiveMaxHP(), p.EffectiveMaxSP())
		}
	})

	t.Run("SyncEquipsPreservesAbStateIn0x1035", func(t *testing.T) {
		cc := &aoiCaptureConn{}
		cli, _ := network.NewClient(cc, nil)
		p := &ZonePlayer{
			Client: cli,
			Char: &database.Character{
				ID: 1,
				TCharacter: database.TCharacter{
					Strength: 5,
				},
			},
			Str: 5,
			LevelParam: classparam.LevelParam{
				Strength: 10,
				MaxHP:    200,
				MaxSP:    100,
			},
			MaxHP: 200,
			MaxSP: 100,
			ActiveStates: map[uint16]*ActiveAbState{
				20: {
					WCMod:     50,
					WCRate:    200, // +20%
					ACMod:     30,
					MHMod:     8,
					MBMod:     6,
					MaxHPMod:  100,
					ExpiresAt: time.Now().Add(time.Minute),
				},
			},
		}
		p.RecalculateAbStateStats()

		// Snapshot antes de equipar
		oldSnap := snapshotPlayerParams(p)

		// Equipar arma con upgrade +3 y opciones
		eqItem := &database.Item{ItemKey: 6001, StorageType: 8, Storage: int16(Slot_Weapon), ItemID: upgWeapon.ID, Flags: 1}
		opts := map[int64]map[int16]int64{
			6001: {
				iotUpgradeGrade:          3,
				iotRandomOptSlotBase:     (int64(11) << 16) | 10, // +10 MH
				iotRandomOptSlotBase + 1: (int64(12) << 16) | 9,  // +9 MB
			},
		}
		p.RecalculateEquipmentStatsWithDetails(ds.ItemStore, ds, []*database.Item{eqItem}, opts)
		sendPlayerParamDiffs(p, oldSnap)

		pkts := decodeCapturedPackets(t, cc.buf.Bytes())
		gotMap := make(map[uint8]uint32)
		got0x1035 := false
		for _, pkt := range pkts {
			if pkt.OpCode == protocol.PROTO_NC_CHAR_BASEPARAMCHANGE_CMD {
				t.Fatalf("must NOT emit PROTO_NC_CHAR_BASEPARAMCHANGE_CMD (0x1034) on equip; 0x1034 overwrites .base and causes red 0")
			}
			if pkt.OpCode == protocol.PROTO_NC_CHAR_CHANGEPARAMCHANGE_CMD && len(pkt.Payload) >= 1 {
				got0x1035 = true
				cnt := int(pkt.Payload[0])
				wantLen := 1 + cnt*5
				if len(pkt.Payload) != wantLen {
					t.Fatalf("0x1035 payload len = %d, want %d (1 + %d*5)", len(pkt.Payload), wantLen, cnt)
				}
				off := 1
				for i := 0; i < cnt; i++ {
					what := pkt.Payload[off]
					val := binary.LittleEndian.Uint32(pkt.Payload[off+1 : off+5])
					gotMap[what] = val
					off += 5
				}
			}
		}
		if !got0x1035 {
			t.Fatalf("expected PROTO_NC_CHAR_CHANGEPARAMCHANGE_CMD (0x1035) packet")
		}

		// Verificar que 0x1035 envió WClow (0x06), WChigh (0x07), MH (0x0E), MB (0x0F) CONSERVANDO los bonos de AbState!
		if gotMap[0x06] != p.EffectiveMinWC() {
			t.Fatalf("0x1035 WClow(0x06) = %d, want %d (must preserve AbWC+AbWCRate)", gotMap[0x06], p.EffectiveMinWC())
		}
		if gotMap[0x07] != p.EffectiveMaxWC() {
			t.Fatalf("0x1035 WChigh(0x07) = %d, want %d (must preserve AbWC+AbWCRate)", gotMap[0x07], p.EffectiveMaxWC())
		}
		if gotMap[0x0E] != p.EffectiveMH() {
			t.Fatalf("0x1035 MH(0x0E) = %d, want %d", gotMap[0x0E], p.EffectiveMH())
		}
		if gotMap[0x0F] != p.EffectiveMB() {
			t.Fatalf("0x1035 MB(0x0F) = %d, want %d", gotMap[0x0F], p.EffectiveMB())
		}
	})

	t.Run("Naked0x1802AndEquipUnequip0x1035Cycle", func(t *testing.T) {
		cc := &aoiCaptureConn{}
		cli, _ := network.NewClient(cc, nil)
		p := &ZonePlayer{
			Client: cli,
			Char: &database.Character{
				ID: 2,
				TCharacter: database.TCharacter{
					Strength:     25,
					Constitute:   20,
					Dexterity:    18,
					Intelligence: 15,
					MentalPower:  12,
				},
			},
			Str: 25,
			End: 20,
			Dex: 18,
			Int: 15,
			Spr: 12,
			LevelParam: classparam.LevelParam{
				Strength:     10,
				Constitution: 10,
				Dexterity:    10,
				Intelligence: 10,
				MentalPower:  10,
				MaxHP:        300,
				MaxSP:        150,
			},
			MaxHP: 300,
			MaxSP: 150,
		}

		// 1. PJ desnudo sin buffs: en 0x1802 (CHAR_PARAMETER_DATA @ payload+2, Str @ +0x10, WClow..MB @ +0x40..+0x8F),
		//    WClow..MB deben tener .base=0 y .change=0 (RulesOfEngagement solo suma Str/Con/Dex/Int/Men en combate).
		ccLogin := &aoiCaptureConn{}
		cliLogin, _ := network.NewClient(ccLogin, nil)
		pw := protocol.NewPacketWriter(protocol.PROTO_NC_MAP_LOGIN_ACK)
		p.WriteDetailedInfoExtra(pw, false)
		_ = cliLogin.SendPacket(pw)
		pktsLogin := decodeCapturedPackets(t, ccLogin.buf.Bytes())
		if len(pktsLogin) != 1 || pktsLogin[0].OpCode != protocol.PROTO_NC_MAP_LOGIN_ACK {
			t.Fatalf("expected 1 PROTO_NC_MAP_LOGIN_ACK packet, got %d", len(pktsLogin))
		}
		payload := pktsLogin[0].Payload
		if len(payload) != 242 {
			t.Fatalf("WriteDetailedInfoExtra payload len = %d, want 242", len(payload))
		}
		// Slots 6..15 = WClow, WChigh, AC, TH, TB, MAlow, MAhigh, MR, MH, MB (offset = 2 + 0x10 + slot*8)
		for slot := 6; slot <= 15; slot++ {
			off := 2 + 0x10 + slot*8
			baseVal := binary.LittleEndian.Uint32(payload[off : off+4])
			changeVal := binary.LittleEndian.Uint32(payload[off+4 : off+8])
			if baseVal != 0 || changeVal != 0 {
				t.Fatalf("naked 0x1802 slot %d: got (base=%d, change=%d), want (0, 0)", slot, baseVal, changeVal)
			}
		}

		// 2. Equipar arma con opciones de AC/TH/TB -> 0x1035 actualiza .change > 0 (azul en UI porque .base sigue en 0)
		oldSnap := snapshotPlayerParams(p)
		eqWeapon := &database.Item{ItemKey: 7001, StorageType: 8, Storage: int16(Slot_Weapon), ItemID: upgWeapon.ID, Flags: 1}
		opts := map[int64]map[int16]int64{
			7001: {
				iotRandomOptSlotBase:     (int64(5) << 16) | 12, // +12 AC (or DEF option)
				iotRandomOptSlotBase + 1: (int64(7) << 16) | 8,  // +8 TH
				iotRandomOptSlotBase + 2: (int64(8) << 16) | 6,  // +6 TB
			},
		}
		p.RecalculateEquipmentStatsWithDetails(ds.ItemStore, ds, []*database.Item{eqWeapon}, opts)
		sendPlayerParamDiffs(p, oldSnap)

		parse0x1035 := func(rawBuf []byte) map[uint8]uint32 {
			out := make(map[uint8]uint32)
			for _, pkt := range decodeCapturedPackets(t, rawBuf) {
				if pkt.OpCode == protocol.PROTO_NC_CHAR_BASEPARAMCHANGE_CMD {
					t.Fatalf("unexpected 0x1034 packet on equip/unequip")
				}
				if pkt.OpCode == protocol.PROTO_NC_CHAR_CHANGEPARAMCHANGE_CMD && len(pkt.Payload) >= 1 {
					cnt := int(pkt.Payload[0])
					if len(pkt.Payload) != 1+cnt*5 {
						t.Fatalf("0x1035 payload len = %d, want %d", len(pkt.Payload), 1+cnt*5)
					}
					for i := 0; i < cnt; i++ {
						off := 1 + i*5
						out[pkt.Payload[off]] = binary.LittleEndian.Uint32(pkt.Payload[off+1 : off+5])
					}
				}
			}
			return out
		}

		eqDeltas := parse0x1035(cc.buf.Bytes())
		if eqDeltas[0x06] == 0 || eqDeltas[0x07] == 0 {
			t.Fatalf("equip 0x1035 expected WClow/WChigh > 0, got %+v", eqDeltas)
		}

		// 3. Desequipar todo -> 0x1035 vuelve .change a 0 (blanco en UI porque .change == .base == 0, nunca rojo)
		cc.buf.Reset()
		oldSnap = snapshotPlayerParams(p)
		p.RecalculateEquipmentStatsWithDetails(ds.ItemStore, ds, nil, nil)
		sendPlayerParamDiffs(p, oldSnap)

		uneqDeltas := parse0x1035(cc.buf.Bytes())
		for _, what := range []uint8{0x06, 0x07} {
			v, ok := uneqDeltas[what]
			if !ok || v != 0 {
				t.Fatalf("unequip 0x1035 param 0x%02X: present=%v val=%d, want present=true val=0", what, ok, v)
			}
		}
	})
}
