package world

import (
	"log"
	"strings"
	"sync"
	"time"

	"github.com/iFeddy/XelionCore/pkg/data/shn"
	"github.com/iFeddy/XelionCore/pkg/database"
	"github.com/iFeddy/XelionCore/pkg/network"
	"github.com/iFeddy/XelionCore/pkg/protocol"
)

const (
	// Límites oficiales de Holy Promise (p_HolyPromise_Set max=30, cooldown de re-ingreso 24h)
	HolyPromiseMaxMembers   = 30
	HolyPromiseMinMasterLv  = 10
	HolyPromiseCooldownDur  = 24 * time.Hour
)

// HolyPromiseRewardEntry modela una fila completa de data/HolyPromiseReward.shn (13 columnas, 72 bytes).
type HolyPromiseRewardEntry struct {
	Level     byte
	Class     byte
	ItemIndex string
	Lot       uint16
	Upgrade   byte
	IOStr     uint32
	IOCon     uint32
	IODex     uint32
	IOInt     uint32
	IOMen     uint32
	Res1      uint32
	Res2      uint32
	Res3      uint32
}

// PendingHolyPromiseRequest representa una solicitud pendiente de promesa sagrada.
type PendingHolyPromiseRequest struct {
	RequesterID   int
	RequesterName string
	TargetID      int
	TargetName    string
	IsRequesterUp bool
}

// HolyPromiseManager gestiona los vínculos de Maestro-Alumno y Promesa Sagrada (Dept 37).
type HolyPromiseManager struct {
	mu             sync.RWMutex
	charRepo       database.CharacterRepository
	pendingInvites map[int]*PendingHolyPromiseRequest // TargetID -> Request
	rewardsByLevel map[byte][]HolyPromiseRewardEntry  // Level -> entries from HolyPromiseReward.shn
	itemIndexToID  map[string]uint16                  // ItemInfo.shn InxName -> ID
	onWMSEvent     func(symbol string, payload map[string]interface{})
}

// NewHolyPromiseManager inicializa el administrador de promesas sagradas con persistencia en Base de Datos.
func NewHolyPromiseManager(charRepo database.CharacterRepository) *HolyPromiseManager {
	return &HolyPromiseManager{
		charRepo:       charRepo,
		pendingInvites: make(map[int]*PendingHolyPromiseRequest),
		rewardsByLevel: make(map[byte][]HolyPromiseRewardEntry),
		itemIndexToID:  make(map[string]uint16),
	}
}

// SetWMSEmitter conecta HolyPromiseManager con el bus S2S World -> Zone.
func (hpm *HolyPromiseManager) SetWMSEmitter(fn func(symbol string, payload map[string]interface{})) {
	hpm.mu.Lock()
	hpm.onWMSEvent = fn
	hpm.mu.Unlock()
}

func (hpm *HolyPromiseManager) emitWMSLocked(symbol string, payload map[string]interface{}) {
	if hpm.onWMSEvent != nil {
		hpm.onWMSEvent(symbol, payload)
	}
}

// LoadRewardSHN indexa todas las 13 columnas de HolyPromiseReward.shn y el mapa InxName->ID de ItemInfo.shn.
func (hpm *HolyPromiseManager) LoadRewardSHN(rewardFile, itemInfoFile *shn.File) int {
	hpm.mu.Lock()
	defer hpm.mu.Unlock()

	hpm.rewardsByLevel = make(map[byte][]HolyPromiseRewardEntry)
	hpm.itemIndexToID = make(map[string]uint16)

	if itemInfoFile != nil {
		for _, row := range itemInfoFile.Rows {
			inx := strings.TrimSpace(row.GetString("InxName"))
			if inx != "" {
				hpm.itemIndexToID[strings.ToLower(inx)] = uint16(row.GetInt("ID"))
			}
		}
	}

	if rewardFile == nil {
		return 0
	}
	total := 0
	for _, row := range rewardFile.Rows {
		entry := HolyPromiseRewardEntry{
			Level:     row.GetByte("Level"),
			Class:     row.GetByte("Class"),
			ItemIndex: strings.TrimSpace(row.GetString("ItemIndex")),
			Lot:       row.GetUint16("Lot"),
			Upgrade:   row.GetByte("Upgrade"),
			IOStr:     row.GetUint32("IO_Str"),
			IOCon:     row.GetUint32("IO_Con"),
			IODex:     row.GetUint32("IO_Dex"),
			IOInt:     row.GetUint32("IO_Int"),
			IOMen:     row.GetUint32("IO_Men"),
			Res1:      row.GetUint32("Res1"),
			Res2:      row.GetUint32("Res2"),
			Res3:      row.GetUint32("Res3"),
		}
		if entry.Level == 0 || entry.ItemIndex == "" || entry.ItemIndex == "-" {
			continue
		}
		if entry.Lot == 0 {
			entry.Lot = 1
		}
		hpm.rewardsByLevel[entry.Level] = append(hpm.rewardsByLevel[entry.Level], entry)
		total++
	}
	return total
}

// LookupRewards devuelve todas las recompensas de HolyPromiseReward.shn aplicables a (level, classID).
func (hpm *HolyPromiseManager) LookupRewards(level, classID byte) []HolyPromiseRewardEntry {
	hpm.mu.RLock()
	defer hpm.mu.RUnlock()

	rows := hpm.rewardsByLevel[level]
	if len(rows) == 0 {
		return nil
	}
	var out []HolyPromiseRewardEntry
	for _, e := range rows {
		if e.Class == 0 || e.Class == classID {
			out = append(out, e)
		}
	}
	return out
}

// ResolveRewardItemID traduce ItemIndex de HolyPromiseReward.shn a ItemID de ItemInfo.shn.
func (hpm *HolyPromiseManager) ResolveRewardItemID(itemIndex string) uint16 {
	hpm.mu.RLock()
	defer hpm.mu.RUnlock()
	return hpm.itemIndexToID[strings.ToLower(strings.TrimSpace(itemIndex))]
}

// HandleSetUpReq procesa la solicitud de promesa sagrada (0x9401 PROTO_NC_HOLY_PROMISE_SET_UP_REQ).
func (hpm *HolyPromiseManager) HandleSetUpReq(client *network.Client, charID, upCharID string, targetClient *network.Client, targetID int) {
	hpm.mu.Lock()
	defer hpm.mu.Unlock()

	reqName := client.CharName
	if reqName == "" {
		reqName = client.Username
	}
	var isUp bool
	if strings.EqualFold(reqName, upCharID) {
		isUp = true
	} else if strings.EqualFold(reqName, charID) {
		isUp = false
	} else {
		_ = client.SendPacket(protocol.New_PROTO_NC_HOLY_PROMISE_SET_UP_ACK(1))
		return
	}

	if targetClient == nil || targetID == 0 || targetID == client.CharacterID {
		_ = client.SendPacket(protocol.New_PROTO_NC_HOLY_PROMISE_SET_UP_ACK(2)) // Target not online or self
		return
	}

	targetName := targetClient.CharName
	if targetName == "" {
		targetName = targetClient.Username
	}
	hpm.pendingInvites[targetID] = &PendingHolyPromiseRequest{
		RequesterID:   client.CharacterID,
		RequesterName: reqName,
		TargetID:      targetID,
		TargetName:    targetName,
		IsRequesterUp: isUp,
	}

	_ = targetClient.SendPacket(protocol.New_PROTO_NC_HOLY_PROMISE_SET_UP_CONFIRM_REQ(charID, upCharID))
	log.Printf("[HolyPromise] '%s' requested holy promise with '%s'", reqName, targetName)
}

// HandleSetUpConfirmAck procesa la respuesta del invitado (0x9405 PROTO_NC_HOLY_PROMISE_SET_UP_CONFIRM_ACK).
func (hpm *HolyPromiseManager) HandleSetUpConfirmAck(client *network.Client, charID, upCharID string, accept byte, requesterClient *network.Client) {
	hpm.mu.Lock()
	defer hpm.mu.Unlock()

	targetID := client.CharacterID
	req, exists := hpm.pendingInvites[targetID]
	if !exists {
		_ = client.SendPacket(protocol.New_PROTO_NC_HOLY_PROMISE_SET_UP_ACK(3))
		return
	}
	delete(hpm.pendingInvites, targetID)

	if accept == 0 {
		_ = client.SendPacket(protocol.New_PROTO_NC_HOLY_PROMISE_SET_UP_ACK(4)) // Rejected
		if requesterClient != nil {
			_ = requesterClient.SendPacket(protocol.New_PROTO_NC_HOLY_PROMISE_SET_UP_ACK(4))
		}
		return
	}

	var downCharNo, upCharNo int
	var masterClient, pupilClient *network.Client
	var masterName, pupilName string
	if req.IsRequesterUp {
		upCharNo = req.RequesterID
		downCharNo = req.TargetID
		masterClient = requesterClient
		pupilClient = client
		masterName = req.RequesterName
		pupilName = req.TargetName
	} else {
		upCharNo = req.TargetID
		downCharNo = req.RequesterID
		masterClient = client
		pupilClient = requesterClient
		masterName = req.TargetName
		pupilName = req.RequesterName
	}

	var masterLv, pupilLv byte = 1, 1
	if hpm.charRepo != nil {
		// 1. Validar niveles reales del maestro y aprendiz
		if mChar, err := hpm.charRepo.GetCharacterByID(upCharNo); err == nil && mChar != nil {
			masterLv = mChar.Level
			if mChar.Name != "" {
				masterName = mChar.Name
			}
		}
		if pChar, err := hpm.charRepo.GetCharacterByID(downCharNo); err == nil && pChar != nil {
			pupilLv = pChar.Level
			if pChar.Name != "" {
				pupilName = pChar.Name
			}
		}
		if masterLv < HolyPromiseMinMasterLv || masterLv < pupilLv {
			_ = client.SendPacket(protocol.New_PROTO_NC_HOLY_PROMISE_SET_UP_ACK(6)) // Level requirement not met
			if requesterClient != nil {
				_ = requesterClient.SendPacket(protocol.New_PROTO_NC_HOLY_PROMISE_SET_UP_ACK(6))
			}
			return
		}

		// 2. Validar ciclos (p_HolyPromise_CheckRing)
		if isRing, err := hpm.charRepo.CheckHolyPromiseRing(downCharNo, upCharNo); err == nil && isRing {
			_ = client.SendPacket(protocol.New_PROTO_NC_HOLY_PROMISE_SET_UP_ACK(7)) // Circular relationship
			if requesterClient != nil {
				_ = requesterClient.SendPacket(protocol.New_PROTO_NC_HOLY_PROMISE_SET_UP_ACK(7))
			}
			return
		}

		// 3. Validar límite de aprendices del maestro (max 30)
		if cnt, err := hpm.charRepo.GetHolyPromiseMemberCount(upCharNo); err == nil && cnt >= HolyPromiseMaxMembers {
			_ = client.SendPacket(protocol.New_PROTO_NC_HOLY_PROMISE_SET_UP_ACK(8)) // Master member list full
			if requesterClient != nil {
				_ = requesterClient.SendPacket(protocol.New_PROTO_NC_HOLY_PROMISE_SET_UP_ACK(8))
			}
			return
		}

		// 4. Validar cooldown de re-ingreso del aprendiz (RejoinableDate) y aceptación del maestro
		now := time.Now()
		if existingDown, err := hpm.charRepo.GetHolyPromise(downCharNo); err == nil && existingDown != nil {
			if !existingDown.RejoinableDate.IsZero() && now.Before(existingDown.RejoinableDate) {
				_ = client.SendPacket(protocol.New_PROTO_NC_HOLY_PROMISE_SET_UP_ACK(9)) // Cooldown active
				if requesterClient != nil {
					_ = requesterClient.SendPacket(protocol.New_PROTO_NC_HOLY_PROMISE_SET_UP_ACK(9))
				}
				return
			}
		}

		if err := hpm.charRepo.SetHolyPromise(downCharNo, upCharNo, 0); err != nil {
			log.Printf("[HolyPromise] Error persisting holy promise (%d, %d): %v", downCharNo, upCharNo, err)
			_ = client.SendPacket(protocol.New_PROTO_NC_HOLY_PROMISE_SET_UP_ACK(5))
			return
		}
	}

	upInfo := protocol.HolyPromiseUpInfo{PromiseCharID: masterName, LogonInfo: 1, Level: masterLv}
	if pupilClient != nil {
		_ = pupilClient.SendPacket(protocol.New_PROTO_NC_HOLY_PROMISE_SET_UP_ACK(0, upInfo))
	}
	if masterClient != nil {
		_ = masterClient.SendPacket(protocol.New_PROTO_NC_HOLY_PROMISE_SET_UP_ACK(0, upInfo))
		_ = masterClient.SendPacket(protocol.New_PROTO_NC_HOLY_PROMISE_ADD_CMD(protocol.HolyPromiseUpInfo{
			PromiseCharID: pupilName,
			LogonInfo:     1,
			Level:         pupilLv,
		}))
	}

	hpm.emitWMSLocked("wms_NC_HOLY_PROMISE_MY_UP_ZONE", map[string]interface{}{
		"char_id":    downCharNo,
		"up_char_id": upCharNo,
	})
	log.Printf("[HolyPromise] Relationship established between Master %d (%s Lv%d) and Pupil %d (%s Lv%d)",
		upCharNo, masterName, masterLv, downCharNo, pupilName, pupilLv)
}

// HandleDelUpReq procesa la disolución solicitada por el alumno (0x9406 PROTO_NC_HOLY_PROMISE_DEL_UP_REQ).
func (hpm *HolyPromiseManager) HandleDelUpReq(client *network.Client, masterClient *network.Client) {
	hpm.mu.Lock()
	defer hpm.mu.Unlock()

	charNo := client.CharacterID
	charName := client.CharName
	if charName == "" {
		charName = client.Username
	}
	if hpm.charRepo != nil {
		data, err := hpm.charRepo.GetHolyPromise(charNo)
		if err == nil && data != nil && data.UpCharNo > 0 {
			_ = hpm.charRepo.DelHolyPromise(charNo, data.UpCharNo)
		} else {
			_ = hpm.charRepo.DelHolyPromiseChar(charNo)
		}
		// Aplicar penalidad de re-ingreso (24h) vía p_HolyPromise_SetDate
		nextAllowed := time.Now().Add(HolyPromiseCooldownDur)
		_ = hpm.charRepo.SetHolyPromiseDate(charNo, nextAllowed, time.Now())
	}

	_ = client.SendPacket(protocol.New_PROTO_NC_HOLY_PROMISE_DEL_UP_ACK(0, 0))
	if masterClient != nil {
		_ = masterClient.SendPacket(protocol.New_PROTO_NC_HOLY_PROMISE_DEL_CMD(charName, 0))
	}
	hpm.emitWMSLocked("wms_NC_HOLY_PROMISE_MY_UP_ZONE", map[string]interface{}{
		"char_id":    charNo,
		"up_char_id": 0,
	})
	log.Printf("[HolyPromise] Pupil '%s' severed relationship with Master (24h cooldown applied)", charName)
}

// HandleDelDownReq procesa la disolución solicitada por el maestro (0x940A PROTO_NC_HOLY_PROMISE_DEL_DOWN_REQ).
func (hpm *HolyPromiseManager) HandleDelDownReq(client *network.Client, downCharName string, pupilID int, pupilClient *network.Client) {
	hpm.mu.Lock()
	defer hpm.mu.Unlock()

	upCharNo := client.CharacterID
	masterName := client.CharName
	if masterName == "" {
		masterName = client.Username
	}
	if hpm.charRepo != nil && pupilID > 0 {
		_ = hpm.charRepo.DelHolyPromise(pupilID, upCharNo)
		// Aplicar cooldown de aceptación al maestro (24h) vía p_HolyPromise_SetDate
		nextAccept := time.Now().Add(HolyPromiseCooldownDur)
		_ = hpm.charRepo.SetHolyPromiseDate(upCharNo, time.Now(), nextAccept)
	}

	_ = client.SendPacket(protocol.New_PROTO_NC_HOLY_PROMISE_DEL_DOWN_ACK(downCharName, 0))
	if pupilClient != nil {
		_ = pupilClient.SendPacket(protocol.New_PROTO_NC_HOLY_PROMISE_DEL_CMD(masterName, 1))
	}
	if pupilID > 0 {
		hpm.emitWMSLocked("wms_NC_HOLY_PROMISE_MY_UP_ZONE", map[string]interface{}{
			"char_id":    pupilID,
			"up_char_id": 0,
		})
	}
	log.Printf("[HolyPromise] Master '%s' severed relationship with Pupil '%s'", masterName, downCharName)
}

// SendHolyPromiseList envía PROTO_NC_HOLY_PROMISE_LIST_CMD (0x9414), saldo de Cen (0x9445) y sincroniza MY_UP_ZONE.
func (hpm *HolyPromiseManager) SendHolyPromiseList(client *network.Client, isOnline func(charID int) bool) {
	if client == nil || client.CharacterID <= 0 || hpm.charRepo == nil {
		return
	}
	charNo := client.CharacterID

	var upInfo protocol.HolyPromiseUpInfo
	var upCharNo int
	if hp, err := hpm.charRepo.GetHolyPromise(charNo); err == nil && hp != nil && hp.UpCharNo > 0 {
		upCharNo = hp.UpCharNo
		upInfo.PromiseCharID = hp.UpCharName
		upInfo.Level = hp.UpLevel
		upInfo.Flags = hp.Flags
		if isOnline != nil && isOnline(hp.UpCharNo) {
			upInfo.LogonInfo = 1
		}
	}

	var memberInfos []protocol.HolyPromiseUpInfo
	if members, err := hpm.charRepo.GetHolyPromiseMembers(charNo); err == nil {
		for _, m := range members {
			if m == nil {
				continue
			}
			var logon uint32
			if isOnline != nil && isOnline(m.CharNo) {
				logon = 1
			}
			memberInfos = append(memberInfos, protocol.HolyPromiseUpInfo{
				PromiseCharID: m.CharName,
				LogonInfo:     logon,
				Level:         m.Level,
				Flags:         m.Flags,
			})
		}
	}

	_ = client.SendPacket(protocol.New_PROTO_NC_HOLY_PROMISE_LIST_CMD(upInfo, 0, memberInfos))

	if remain, err := hpm.charRepo.GetHolyPromiseRemainMoney(charNo); err == nil && remain > 0 {
		_ = client.SendPacket(protocol.New_PROTO_NC_HOLY_PROMISE_CLIENT_GET_REMAIN_MONEY_CMD(uint64(remain)))
	}

	hpm.mu.RLock()
	hpm.emitWMSLocked("wms_NC_HOLY_PROMISE_MY_UP_ZONE", map[string]interface{}{
		"char_id":    charNo,
		"up_char_id": upCharNo,
	})
	hpm.mu.RUnlock()
}

// BroadcastLogin notifica a maestro y aprendices online la conexión del personaje (0x9416).
func (hpm *HolyPromiseManager) BroadcastLogin(charNo int, charName string, findClient func(charID int) *network.Client) {
	hpm.broadcastPresence(charNo, protocol.New_PROTO_NC_HOLY_PROMISE_LOGIN_CMD(charName), findClient)
}

// BroadcastLogout notifica a maestro y aprendices online la desconexión del personaje (0x9417).
func (hpm *HolyPromiseManager) BroadcastLogout(charNo int, charName string, findClient func(charID int) *network.Client) {
	hpm.broadcastPresence(charNo, protocol.New_PROTO_NC_HOLY_PROMISE_LOGOUT_CMD(charName), findClient)
}

func (hpm *HolyPromiseManager) broadcastPresence(charNo int, pkt *protocol.PacketWriter, findClient func(charID int) *network.Client) {
	if charNo <= 0 || hpm.charRepo == nil || findClient == nil || pkt == nil {
		return
	}
	if hp, err := hpm.charRepo.GetHolyPromise(charNo); err == nil && hp != nil && hp.UpCharNo > 0 {
		if c := findClient(hp.UpCharNo); c != nil {
			_ = c.SendPacket(pkt)
		}
	}
	if members, err := hpm.charRepo.GetHolyPromiseMembers(charNo); err == nil {
		for _, m := range members {
			if m != nil {
				if c := findClient(m.CharNo); c != nil {
					_ = c.SendPacket(pkt)
				}
			}
		}
	}
}

// OnMemberLevelUp notifica PROTO_NC_HOLY_PROMISE_LEVEL_CMD (0x9419) y otorga recompensas de HolyPromiseReward.shn (0x941A).
func (hpm *HolyPromiseManager) OnMemberLevelUp(charNo int, charName string, classID, newLevel byte, findClient func(charID int) *network.Client) []HolyPromiseRewardEntry {
	if charNo <= 0 || hpm.charRepo == nil {
		return nil
	}
	hpm.broadcastPresence(charNo, protocol.New_PROTO_NC_HOLY_PROMISE_LEVEL_CMD(charName, newLevel), findClient)

	// Verificar si el personaje tiene maestro activo (es aprendiz) para otorgar recompensas de nivel
	hp, err := hpm.charRepo.GetHolyPromise(charNo)
	if err != nil || hp == nil || hp.UpCharNo <= 0 {
		return nil
	}
	rewards := hpm.LookupRewards(newLevel, classID)
	if len(rewards) == 0 {
		return nil
	}
	var pktItems []protocol.HolyPromiseRewardItemEntry
	for _, r := range rewards {
		itemID := hpm.ResolveRewardItemID(r.ItemIndex)
		pktItems = append(pktItems, protocol.HolyPromiseRewardItemEntry{
			ItemID:  itemID,
			Lot:     r.Lot,
			Upgrade: r.Upgrade,
		})
	}
	if findClient != nil {
		if pupilClient := findClient(charNo); pupilClient != nil {
			_ = pupilClient.SendPacket(protocol.New_PROTO_NC_HOLY_PROMISE_REWARD_ITEM_CMD(pktItems))
		}
	}
	return rewards
}
