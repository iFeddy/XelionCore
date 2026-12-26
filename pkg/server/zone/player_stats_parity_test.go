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

	// Buscar un arma con BasicUpInx > 0 en ItemInfo.shn que exista en UpgradeInfo.shn (y sin GradeItemOption para base limpia)
	var upgWeapon *item.ItemInfo
	var upgBonusVal uint32
	var upgFactor int
	upTbl := ds.GetSHN("UpgradeInfo")
	if upTbl == nil {
		t.Fatalf("UpgradeInfo.shn not loaded")
	}
	gioTbl := ds.GetSHN("GradeItemOption")
	for id := uint16(1); id < 20000; id++ {
		info, ok := ds.ItemStore.GetItemInfo(id)
		if !ok || info == nil || info.BasicUpInx == 0 || info.MaxWC == 0 {
			continue
		}
		if gioTbl != nil && gioTbl.FindRow("ItemIndex", info.InxName) != nil {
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
		// RandomOptionType oficial de Zone.pdb (0..14):
		// 0=STR, 5=TH, 6=CRI, 7=WC, 8=AC, 9=MA, 10=MR, 11=TB, 12=CRITICAL_TB, 13=DEMANDLVDOWN, 14=MAXHP
		opts := map[int64]map[int16]int64{
			5001: {
				iotUpgradeGrade:          3,                      // +3 upgrade
				iotRandomOptSlotBase:     (int64(0) << 16) | 7,   // +7 STR
				iotRandomOptSlotBase + 1: (int64(5) << 16) | 15,  // +15 TH
				iotRandomOptSlotBase + 2: (int64(11) << 16) | 12, // +12 TB
				iotRandomOptSlotBase + 3: (int64(14) << 16) | 120, // +120 MaxHP
				iotRandomOptSlotBase + 4: (int64(12) << 16) | 9,  // +9 CriticalTB
			},
		}

		p.RecalculateEquipmentStatsWithDetails(ds.ItemStore, ds, []*database.Item{eqItem}, opts)

		wantMinWC := upgWeapon.MinWC + upgBonusVal
		wantMaxWC := upgWeapon.MaxWC + upgBonusVal
		if p.EquipMinWC != wantMinWC || p.EquipMaxWC != wantMaxWC {
			t.Fatalf("upgrade +3 (UpFactor=%d, bonus=%d): got WC=(%d,%d), want (%d,%d)",
				upgFactor, upgBonusVal, p.EquipMinWC, p.EquipMaxWC, wantMinWC, wantMaxWC)
		}
		if p.EquipStr != 7 || p.EquipTH != upgWeapon.TH+15 || p.EquipTB != upgWeapon.TB+12 || p.EquipCriTB != upgWeapon.CriTB+9 {
			t.Fatalf("item options mismatch: EquipStr=%d EquipTH=%d EquipTB=%d EquipCriTB=%d", p.EquipStr, p.EquipTH, p.EquipTB, p.EquipCriTB)
		}
		if p.EquipMaxHP != 120 {
			t.Fatalf("item MaxHP option mismatch: EquipMaxHP=%d, want 120", p.EquipMaxHP)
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
		// +2+0x10 = Str.base (LevelParam + Alloc = 20+10 = 30), +2+0x14 = Str.change (30+7 = 37)
		gotStrBase := binary.LittleEndian.Uint32(payload[2+0x10 : 2+0x14])
		gotStrChg := binary.LittleEndian.Uint32(payload[2+0x14 : 2+0x18])
		if gotStrBase != 20+10 || gotStrChg != 20+10+7 {
			t.Fatalf("0x1802 Str=(%d,%d), want (30,37)", gotStrBase, gotStrChg)
		}
		// WClow.change @ +2+0x44, WChigh.change @ +2+0x4C (Zone.exe @ 0x00503E2E / 0x00503E59: ROE(Total.Str + EquipWC) + FreeStatTable[Str])
		gotWCMin := binary.LittleEndian.Uint32(payload[2+0x44 : 2+0x48])
		gotWCMax := binary.LittleEndian.Uint32(payload[2+0x4C : 2+0x50])
		expWCMin := applyStatWithRate(p.EffectiveStr()+wantMinWC, 20, 100) + uint32(p.FreeBonus.PhysicalAttack)
		expWCMax := applyStatWithRate(p.EffectiveStr()+wantMaxWC, 20, 100) + uint32(p.FreeBonus.PhysicalAttack)
		if gotWCMin != expWCMin || gotWCMax != expWCMax {
			t.Fatalf("0x1802 WC=(%d,%d), want (%d,%d) [ROE(Str+EquipWC)+FreeStat+AbState]", gotWCMin, gotWCMax, expWCMin, expWCMax)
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

		// Equipar arma con upgrade +3 y opciones oficiales (5=TH, 11=TB)
		eqItem := &database.Item{ItemKey: 6001, StorageType: 8, Storage: int16(Slot_Weapon), ItemID: upgWeapon.ID, Flags: 1}
		opts := map[int64]map[int16]int64{
			6001: {
				iotUpgradeGrade:          3,
				iotRandomOptSlotBase:     (int64(5) << 16) | 10, // +10 TH (Aim)
				iotRandomOptSlotBase + 1: (int64(11) << 16) | 9, // +9 TB (Evasion)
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

		// Verificar que 0x1035 envió WClow (0x06), WChigh (0x07), TH (0x09), TB (0x0A) CONSERVANDO los bonos de AbState!
		if gotMap[0x06] != p.EffectiveMinWC() {
			t.Fatalf("0x1035 WClow(0x06) = %d, want %d (must preserve AbWC+AbWCRate)", gotMap[0x06], p.EffectiveMinWC())
		}
		if gotMap[0x07] != p.EffectiveMaxWC() {
			t.Fatalf("0x1035 WChigh(0x07) = %d, want %d (must preserve AbWC+AbWCRate)", gotMap[0x07], p.EffectiveMaxWC())
		}
		if gotMap[0x09] != p.EffectiveTH() {
			t.Fatalf("0x1035 TH(0x09) = %d, want %d", gotMap[0x09], p.EffectiveTH())
		}
		if gotMap[0x0A] != p.EffectiveTB() {
			t.Fatalf("0x1035 TB(0x0A) = %d, want %d", gotMap[0x0A], p.EffectiveTB())
		}
		// MH/MB de AbState siguen preservados en EffectiveMH/EffectiveMB sin sobrescribirse
		if p.EffectiveMH() != upgWeapon.HitRatePlus+8 || p.EffectiveMB() != upgWeapon.EvaRatePlus+6 {
			t.Fatalf("EffectiveMH/MB AbState not preserved: got (%d,%d), want (%d,%d)",
				p.EffectiveMH(), p.EffectiveMB(), upgWeapon.HitRatePlus+8, upgWeapon.EvaRatePlus+6)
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

		// 1. PJ desnudo sin buffs: en 0x1802 (CHAR_PARAMETER_DATA @ payload+2),
		//    Zone.exe @ 0x00503C10 sobrescribe Total.WClow..MR con ROE(Str..Men) + FreeStatTable, mientras .base=0.
		p.RecalculateBaseVitals(ds)
		nakedMaxHP := p.EffectiveMaxHP()
		nakedMaxSP := p.EffectiveMaxSP()
		nakedMinWC := p.EffectiveMinWC()
		nakedMaxWC := p.EffectiveMaxWC()
		nakedAC := p.EffectiveAC()
		nakedMR := p.EffectiveMR()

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
		// Slots 6..13 = WClow, WChigh, AC, TH, TB, MAlow, MAhigh, MR (.base == 0, .change == Effective* > 0)
		wantChanges := []uint32{
			p.EffectiveMinWC(), p.EffectiveMaxWC(), p.EffectiveAC(), p.EffectiveTH(),
			p.EffectiveTB(), p.EffectiveMinMA(), p.EffectiveMaxMA(), p.EffectiveMR(),
		}
		for i, wantChg := range wantChanges {
			slot := 6 + i
			off := 2 + 0x10 + slot*8
			baseVal := binary.LittleEndian.Uint32(payload[off : off+4])
			changeVal := binary.LittleEndian.Uint32(payload[off+4 : off+8])
			if baseVal != 0 || changeVal != wantChg || changeVal == 0 {
				t.Fatalf("naked 0x1802 slot %d: got (base=%d, change=%d), want (0, %d)", slot, baseVal, changeVal, wantChg)
			}
		}

		// 2. Equipar arma con END +2 y SPR +2 -> debe sumar +10 MaxHP (2*5) y +10 MaxSP (2*5),
		//    subir AC (+2) y MR (+2), y notificar todo vía 0x1035 (NUNCA 0x1034).
		oldSnap := snapshotPlayerParams(p)
		eqWeapon := &database.Item{ItemKey: 7001, StorageType: 8, Storage: int16(Slot_Weapon), ItemID: upgWeapon.ID, Flags: 1}
		opts := map[int64]map[int16]int64{
			7001: {
				iotRandomOptSlotBase:     (int64(1) << 16) | 2, // +2 END => +10 MaxHP, +2 AC
				iotRandomOptSlotBase + 1: (int64(4) << 16) | 2, // +2 SPR => +10 MaxSP, +2 MR
			},
		}
		p.RecalculateEquipmentStatsWithDetails(ds.ItemStore, ds, []*database.Item{eqWeapon}, opts)
		sendPlayerParamDiffs(p, oldSnap)

		if p.EffectiveMaxHP() != nakedMaxHP+10 {
			t.Fatalf("END +2 on weapon: EffectiveMaxHP = %d, want %d (+10 HP per Zone.exe 0x00449610)", p.EffectiveMaxHP(), nakedMaxHP+10)
		}
		if p.EffectiveMaxSP() != nakedMaxSP+10 {
			t.Fatalf("SPR +2 on weapon: EffectiveMaxSP = %d, want %d (+10 SP per Zone.exe 0x00449660)", p.EffectiveMaxSP(), nakedMaxSP+10)
		}
		if p.EffectiveAC() != nakedAC+2 {
			t.Fatalf("END +2 on weapon: EffectiveAC = %d, want %d (+2 AC)", p.EffectiveAC(), nakedAC+2)
		}
		if p.EffectiveMR() != nakedMR+2 {
			t.Fatalf("SPR +2 on weapon: EffectiveMR = %d, want %d (+2 MR)", p.EffectiveMR(), nakedMR+2)
		}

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
		if eqDeltas[0x10] != nakedMaxHP+10 || eqDeltas[0x11] != nakedMaxSP+10 {
			t.Fatalf("equip 0x1035 expected MaxHP=%d MaxSP=%d, got %+v", nakedMaxHP+10, nakedMaxSP+10, eqDeltas)
		}
		if eqDeltas[0x08] != nakedAC+2 || eqDeltas[0x0D] != nakedMR+2 {
			t.Fatalf("equip 0x1035 expected AC=%d MR=%d, got %+v", nakedAC+2, nakedMR+2, eqDeltas)
		}

		// 3. Desequipar todo -> 0x1035 restaura los valores desnudos exactos (ROE + FreeStatTable, nunca 0 rojo)
		cc.buf.Reset()
		oldSnap = snapshotPlayerParams(p)
		p.RecalculateEquipmentStatsWithDetails(ds.ItemStore, ds, nil, nil)
		sendPlayerParamDiffs(p, oldSnap)

		uneqDeltas := parse0x1035(cc.buf.Bytes())
		if uneqDeltas[0x06] != nakedMinWC || uneqDeltas[0x07] != nakedMaxWC || uneqDeltas[0x08] != nakedAC || uneqDeltas[0x10] != nakedMaxHP || uneqDeltas[0x11] != nakedMaxSP {
			t.Fatalf("unequip 0x1035 mismatch: got %+v, want WC=(%d,%d) AC=%d MaxHP=%d MaxSP=%d",
				uneqDeltas, nakedMinWC, nakedMaxWC, nakedAC, nakedMaxHP, nakedMaxSP)
		}
	})

	t.Run("LevelUpAndStatRemainPoints0x105B", func(t *testing.T) {
		h, _, player, _ := setupFase12TestEnvironment(t)
		h.dataStore = ds
		h.classStore = ds.ClassStore
		h.itemStore = ds.ItemStore

		cc := &aoiCaptureConn{}
		cli, _ := network.NewClient(cc, nil)
		player.Client = cli
		h.mu.Lock()
		h.players[cli] = player
		h.mu.Unlock()

		player.Char.Job = 1
		player.Char.Level = 1
		player.Char.TCharacter.Level = 1
		player.Char.TCharacter.Strength = 0
		player.Char.TCharacter.Constitute = 0
		player.Char.TCharacter.Dexterity = 0
		player.Char.TCharacter.Intelligence = 0
		player.Char.TCharacter.MentalPower = 0
		player.Char.TCharacter.RedistributePoint = 0 // 0 en DB igual que personajes nuevos reales
		player.Str, player.End, player.Dex, player.Int, player.Spr = 0, 0, 0, 0, 0
		if lp, ok := ds.ClassStore.GetParam("Fighter", 1); ok && lp != nil {
			player.LevelParam = *lp
		}
		player.RecalculateBaseVitals(ds)

		// 1. Al subir de Lv.1 a Lv.5 por EXP, debe emitir 0x105B con los puntos de ExpTable.json (fig Lv.5 = 5)
		wantLv5Pts := uint8(ds.CombatStore.GetTotalStatPoints(5, "fig"))
		if wantLv5Pts < 2 {
			t.Fatalf("expected ExpTable[5].classStatPoints['fig'] >= 2, got %d", wantLv5Pts)
		}
		nextExp5, _ := ds.CombatStore.GetNextExp(4)
		h.AddPlayerExpAndCheckLevelUp(player, uint64(nextExp5)+100, 1, 1, 0, 0, "Rou")

		if player.Char.Level < 5 {
			t.Fatalf("expected level >= 5 after EXP gain, got %d", player.Char.Level)
		}
		var lastRemain uint8
		var saw0x105B bool
		for _, pkt := range decodeCapturedPackets(t, cc.buf.Bytes()) {
			if pkt.OpCode == protocol.PROTO_NC_CHAR_STAT_REMAINPOINT_CMD && len(pkt.Payload) == 1 {
				saw0x105B = true
				lastRemain = pkt.Payload[0]
			}
		}
		wantCurPts := uint8(ds.CombatStore.GetTotalStatPoints(int(player.Char.Level), "fig"))
		if !saw0x105B || lastRemain != wantCurPts {
			t.Fatalf("level-up 0x105B: saw=%v remain=%d, want %d", saw0x105B, lastRemain, wantCurPts)
		}

		// 2. Asignar +1 END vía 0x105C (con RedistributePoint=0 en DB) debe tener éxito,
		//    subir MaxHP en +5 y emitir 0x105F + 0x1035 + 0x105B (remain-1).
		hpBefore := player.EffectiveMaxHP()
		cc.buf.Reset()
		incPkt := protocol.NewPacketWriter(protocol.PROTO_NC_CHAR_STAT_INCPOINT_REQ)
		incPkt.WriteUint8(1) // 1 = END (Constitute)
		h.HandlePacket(cli, protocol.NewPacket(incPkt.Data()))

		if player.Char.TCharacter.Constitute != 1 || player.End != 1 {
			t.Fatalf("expected Constitute=1 after 0x105C, got db=%d mem=%d", player.Char.TCharacter.Constitute, player.End)
		}
		if player.EffectiveMaxHP() != hpBefore+5 {
			t.Fatalf("expected +5 MaxHP after +1 END, got %d -> %d", hpBefore, player.EffectiveMaxHP())
		}
		var sawSuc, saw1034End, saw1035, sawFreeHP, sawRemAfter bool
		var remAfter uint8
		var freeHPVal uint32
		for _, pkt := range decodeCapturedPackets(t, cc.buf.Bytes()) {
			switch pkt.OpCode {
			case protocol.PROTO_NC_CHAR_STAT_INCPOINTSUC_ACK:
				sawSuc = true
			case protocol.PROTO_NC_CHAR_BASEPARAMCHANGE_CMD:
				if len(pkt.Payload) >= 6 && pkt.Payload[1] == 0x01 {
					saw1034End = true
				}
			case protocol.PROTO_NC_CHAR_CHANGEPARAMCHANGE_CMD:
				saw1035 = true
				cnt := int(pkt.Payload[0])
				for i := 0; i < cnt && 1+i*5+5 <= len(pkt.Payload); i++ {
					off := 1 + i*5
					if pkt.Payload[off] == 0x1A { // FreeStat MaxHP
						sawFreeHP = true
						freeHPVal = binary.LittleEndian.Uint32(pkt.Payload[off+1 : off+5])
					}
				}
			case protocol.PROTO_NC_CHAR_STAT_REMAINPOINT_CMD:
				if len(pkt.Payload) == 1 {
					sawRemAfter = true
					remAfter = pkt.Payload[0]
				}
			}
		}
		if !sawSuc || !saw1034End || !saw1035 || !sawFreeHP || freeHPVal != 5 || !sawRemAfter || remAfter != wantCurPts-1 {
			t.Fatalf("after 0x105C: suc=%v 0x1034(END)=%v 0x1035=%v FreeHP(0x1A)=%v(%d) 0x105B=%v rem=%d (want %d)",
				sawSuc, saw1034End, saw1035, sawFreeHP, freeHPVal, sawRemAfter, remAfter, wantCurPts-1)
		}

		// 3. Probar &statpoints <num> y &statpoints reset (AdminLvSet.shn ALS_Lv=100)
		if reqLv, ok := ds.AdminLvCatalog.RequiredLevel("statpoints"); !ok || reqLv != 100 {
			t.Fatalf("AdminLvSet.shn debe definir 'statpoints' con ALS_Lv=100 (got ok=%v lv=%d)", ok, reqLv)
		}
		player.Char.AdminLevel = 100
		remBeforeAdd := h.calcRemainStatPoints(player)
		if !h.handleGMCommand(player, "&statpoints 25") {
			t.Fatalf("&statpoints 25 should be handled as GM command")
		}
		if got := h.calcRemainStatPoints(player); got != remBeforeAdd+25 {
			t.Fatalf("after &statpoints 25: remain=%d, want %d", got, remBeforeAdd+25)
		}
		if !h.handleGMCommand(player, "&statpoints reset") {
			t.Fatalf("&statpoints reset should be handled as GM command")
		}
		if player.Char.TCharacter.Constitute != 0 || player.End != 0 || player.FreeBonus.MaxHP != 0 {
			t.Fatalf("after &statpoints reset: Constitute=%d End=%d FreeMaxHP=%d, want all 0",
				player.Char.TCharacter.Constitute, player.End, player.FreeBonus.MaxHP)
		}
		if got := h.calcRemainStatPoints(player); got != wantCurPts {
			t.Fatalf("after &statpoints reset: remain=%d, want ExpTable[level].classStatPoints[job]=%d", got, wantCurPts)
		}
	})

	t.Run("SetJobStrictTreeAndPackets", func(t *testing.T) {
		if reqLv, ok := ds.AdminLvCatalog.RequiredLevel("setjob"); !ok || reqLv != 100 {
			t.Fatalf("AdminLvSet.shn debe definir 'setjob' con ALS_Lv=100 (got ok=%v lv=%d)", ok, reqLv)
		}

		h, _, player, _ := setupFase12TestEnvironment(t)
		h.dataStore = ds
		h.classStore = ds.ClassStore
		h.itemStore = ds.ItemStore
		player.Char.AdminLevel = 100
		player.Char.Level = 100
		player.Char.TCharacter.Level = 100
		player.Char.Job = 1 // Fighter
		player.Char.TCharacter.Class = 1
		player.Char.TCharacter.Strength = 0
		player.Char.TCharacter.Constitute = 0
		player.Char.TCharacter.Dexterity = 0
		player.Char.TCharacter.Intelligence = 0
		player.Char.TCharacter.MentalPower = 0
		player.Str, player.End, player.Dex, player.Int, player.Spr = 0, 0, 0, 0, 0
		if lp, ok := ds.ClassStore.GetParam("Fighter", 100); ok && lp != nil {
			player.LevelParam = *lp
		}
		player.RecalculateBaseVitals(ds)

		cc := &aoiCaptureConn{}
		cli, _ := network.NewClient(cc, nil)
		player.Client = cli

		// 1. Prohibido saltear tiers: Fighter(1) -> Gladiator(4) debe ser rechazado
		if !h.handleGMCommand(player, "&setjob gla") {
			t.Fatalf("&setjob gla should be handled as GM command")
		}
		if player.Char.Job != 1 {
			t.Fatalf("Fighter must NOT skip to Gladiator: got job=%d", player.Char.Job)
		}

		// 2. Prohibido mezclar ramas: Fighter(1) -> Assassin(25) debe ser rechazado
		if !h.handleGMCommand(player, "&setjob ass") {
			t.Fatalf("&setjob ass should be handled as GM command")
		}
		if player.Char.Job != 1 {
			t.Fatalf("Fighter must NOT cross-branch to Assassin: got job=%d", player.Char.Job)
		}

		// 3. Promoción válida paso a paso: Fighter(1) -> cfig(2) -> 3(war) -> gla(4)
		for _, tc := range []struct {
			cmd     string
			wantJob byte
		}{
			{"&setjob cfig", 2},
			{"&setjob 3", 3},
			{"&setjob gla", 4},
		} {
			cc.buf.Reset()
			if !h.handleGMCommand(player, tc.cmd) {
				t.Fatalf("%s should be handled as GM command", tc.cmd)
			}
			if player.Char.Job != tc.wantJob || player.Char.TCharacter.Class != tc.wantJob {
				t.Fatalf("after %s: got job=%d class=%d, want %d", tc.cmd, player.Char.Job, player.Char.TCharacter.Class, tc.wantJob)
			}
			var sawPromoteAck, sawRemain bool
			var ackClass byte
			for _, pkt := range decodeCapturedPackets(t, cc.buf.Bytes()) {
				switch pkt.OpCode {
				case protocol.PROTO_NC_CHAR_PROMOTE_ACK:
					if len(pkt.Payload) == 1 {
						sawPromoteAck = true
						ackClass = pkt.Payload[0]
					}
				case protocol.PROTO_NC_CHAR_STAT_REMAINPOINT_CMD:
					if len(pkt.Payload) == 1 {
						sawRemain = true
					}
				}
			}
			if !sawPromoteAck || ackClass != tc.wantJob {
				t.Fatalf("after %s: expected PROTO_NC_CHAR_PROMOTE_ACK(0x1059) with class=%d, got saw=%v val=%d", tc.cmd, tc.wantJob, sawPromoteAck, ackClass)
			}
			if !sawRemain {
				t.Fatalf("after %s: expected PROTO_NC_CHAR_STAT_REMAINPOINT_CMD(0x105B)", tc.cmd)
			}
		}

		// 4. Cleric(6) -> Assassin(25) prohibido
		if CanPromoteToClass(6, 25) {
			t.Fatalf("Cleric(6) -> Assassin(25) must be forbidden")
		}
	})
}
