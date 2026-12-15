package world

import (
	"encoding/json"
	"log"
	"os"
	"path/filepath"
	"sync"
	"sync/atomic"
	"time"

	"github.com/iFeddy/XelionCore/pkg/database"
	"github.com/iFeddy/XelionCore/pkg/network"
	"github.com/iFeddy/XelionCore/pkg/protocol"
)

// Asistencia Diaria XelionCore (ciclo de 28 días por mes calendario).
//
// Fuente de verdad única:
//   - data/World/Attendance/AttendanceReward.json:
//     * joinKeepMinutes: minutos online continuos para ganar el día.
//     * milestones:      cofres de hito (type "week" = semana N completa, "days" = count días acumulados).
//     * daily:           premio diario de cada día 1..28.
//
// Persistencia oficial:
//   - tAttendance       (usp_Attendance_setCall):   día ganado (tiempo online cumplido).
//   - tAttendanceReward (usp_Attendance_setReward): premio cobrado, dEventDate = inicio del mes (ciclo).
//
// nRewardID en PROTO_NC_CHAR_EVENT_ATTENDANCE_REWARD_REQ / RewardList de 0x10ED:
//   - 1..28      = premio diario del día N.
//   - rewardId   = cofre de hito de AttendanceReward.json (101..103 semanas, 128 día 28).

const (
	attendCycleDays        = 28
	attendDefaultKeepMin   = 30
	attendRewardStorage    = 2 // Reward Inventory (Zone.exe so_ply_FillRewardInven, nStorageType = 2)
	attendErrNone   uint16 = 0
	attendErrFail   uint16 = 1
	attendErrNotYet uint16 = 2
	attendErrDup    uint16 = 3
)

// AttendanceDailyReward es una entrada diaria de AttendanceReward.json.
type AttendanceDailyReward struct {
	Day      int    `json:"day"`
	ItemInx  string `json:"itemInx"`
	Quantity int    `json:"quantity"`
}

// AttendanceMilestoneReward es un cofre de hito de AttendanceReward.json.
type AttendanceMilestoneReward struct {
	RewardID int    `json:"rewardId"`
	Type     string `json:"type"` // "week" (semana N completa) o "days" (count días acumulados)
	Count    int    `json:"count"`
	ItemInx  string `json:"itemInx"`
	Quantity int    `json:"quantity"`
}

// AttendanceRewardConfig modela data/World/Attendance/AttendanceReward.json.
type AttendanceRewardConfig struct {
	JoinKeepMinutes int                         `json:"joinKeepMinutes"`
	Milestones      []AttendanceMilestoneReward `json:"milestones"`
	Daily           []AttendanceDailyReward     `json:"daily"`
}

// LoadAttendanceRewardConfig carga AttendanceReward.json.
func LoadAttendanceRewardConfig(path string) (*AttendanceRewardConfig, error) {
	raw, err := os.ReadFile(path)
	if err != nil {
		return nil, err
	}
	var cfg AttendanceRewardConfig
	if err := json.Unmarshal(raw, &cfg); err != nil {
		return nil, err
	}
	return &cfg, nil
}

type attendSession struct {
	charID    int
	dayStart  time.Time
	keepTimer *time.Timer
	dayTimer  *time.Timer
}

type attendanceManager struct {
	h          *Handler
	mu         sync.Mutex
	sessions   map[*network.Client]*attendSession
	daily      map[int]AttendanceDailyReward
	milestones map[byte]AttendanceMilestoneReward
	keep       time.Duration
	itemKeySeq atomic.Int64
}

func newAttendanceManager(h *Handler) *attendanceManager {
	m := &attendanceManager{
		h:          h,
		sessions:   make(map[*network.Client]*attendSession),
		daily:      make(map[int]AttendanceDailyReward),
		milestones: make(map[byte]AttendanceMilestoneReward),
		keep:       attendDefaultKeepMin * time.Minute,
	}
	// Desfase de 2^52 sobre UnixMicro para no colisionar con las nItemKey generadas por ZoneService.
	m.itemKeySeq.Store(time.Now().UnixMicro() + (int64(1) << 52))

	if ds := h.dataStore; ds != nil {
		cfgPath := filepath.Join(ds.DataDir, "World", "Attendance", "AttendanceReward.json")
		if cfg, err := LoadAttendanceRewardConfig(cfgPath); err == nil {
			if cfg.JoinKeepMinutes > 0 {
				m.keep = time.Duration(cfg.JoinKeepMinutes) * time.Minute
			}
			for _, d := range cfg.Daily {
				if d.Day >= 1 && d.Day <= attendCycleDays {
					m.daily[d.Day] = d
				}
			}
			for _, ms := range cfg.Milestones {
				if ms.RewardID > attendCycleDays && ms.RewardID <= 255 {
					m.milestones[byte(ms.RewardID)] = ms
				}
			}
		} else {
			log.Printf("[World][Attendance] Warning: no se pudo cargar %s: %v", cfgPath, err)
		}
	}
	return m
}

func (h *Handler) attendance() *attendanceManager {
	h.attendOnce.Do(func() {
		h.attendMgr = newAttendanceManager(h)
	})
	return h.attendMgr
}

func attendMonthStart(t time.Time) time.Time {
	lt := t.Local()
	return time.Date(lt.Year(), lt.Month(), 1, 0, 0, 0, 0, lt.Location())
}

func attendDayStart(t time.Time) time.Time {
	lt := t.Local()
	return time.Date(lt.Year(), lt.Month(), lt.Day(), 0, 0, 0, 0, lt.Location())
}

// earnedDays devuelve AttendanceArray[28] del mes actual (1 = tiempo online cumplido ese día).
func (m *attendanceManager) earnedDays(charID int, monthStart time.Time) [attendCycleDays]byte {
	var arr [attendCycleDays]byte
	repo := m.h.getProgRepo()
	if repo == nil {
		return arr
	}
	end := monthStart.AddDate(0, 0, attendCycleDays).Add(-time.Second)
	dates, err := repo.GetAttendance(charID, monthStart, end)
	if err != nil {
		log.Printf("[World][Attendance] GetAttendance failed for char %d: %v", charID, err)
		return arr
	}
	for _, d := range dates {
		ld := d.Local()
		if ld.Year() == monthStart.Year() && ld.Month() == monthStart.Month() && ld.Day() >= 1 && ld.Day() <= attendCycleDays {
			arr[ld.Day()-1] = 1
		}
	}
	return arr
}

// claimedRewards devuelve los nRewardID cobrados en el ciclo (mes) actual.
func (m *attendanceManager) claimedRewards(charID int, monthStart time.Time) []byte {
	repo := m.h.getProgRepo()
	if repo == nil {
		return nil
	}
	rewards, err := repo.GetAttendanceRewards(charID, monthStart.Add(-time.Second))
	if err != nil {
		log.Printf("[World][Attendance] GetAttendanceRewards failed for char %d: %v", charID, err)
		return nil
	}
	seen := make(map[byte]bool)
	var out []byte
	for _, r := range rewards {
		ed := r.EventDate.Local()
		if ed.Year() != monthStart.Year() || ed.Month() != monthStart.Month() || r.RewardID < 0 || r.RewardID > 255 {
			continue
		}
		id := byte(r.RewardID)
		if !seen[id] {
			seen[id] = true
			out = append(out, id)
		}
	}
	return out
}

// sendList emite PROTO_NC_CHAR_EVENT_ATTENDANCE_LIST_CLIENT_CMD (0x10ED) con el estado del ciclo actual.
func (m *attendanceManager) sendList(client *network.Client) {
	if client == nil || client.CharacterID <= 0 {
		return
	}
	now := time.Now().Local()
	monthStart := attendMonthStart(now)
	curIndex := byte(now.Day() - 1)
	if now.Day() > attendCycleDays {
		curIndex = attendCycleDays // fuera del ciclo (días 29..31): ningún índice activo
	}
	arr := m.earnedDays(client.CharacterID, monthStart)
	rewards := m.claimedRewards(client.CharacterID, monthStart)
	_ = client.SendPacket(protocol.New_PROTO_NC_CHAR_EVENT_ATTENDANCE_LIST_CLIENT_CMD(monthStart, curIndex, arr, rewards))
}

// StartSession arranca el conteo de tiempo online del día al entrar al juego.
// Si la sesión ya existe para el mismo personaje (cambio de mapa) no reinicia el conteo ni reenvía la lista.
func (m *attendanceManager) StartSession(client *network.Client) {
	if client == nil || client.CharacterID <= 0 {
		return
	}
	m.mu.Lock()
	if s, ok := m.sessions[client]; ok && s.charID == client.CharacterID {
		m.mu.Unlock()
		return
	}
	if old, ok := m.sessions[client]; ok {
		old.stop()
	}
	s := &attendSession{charID: client.CharacterID}
	m.sessions[client] = s
	m.mu.Unlock()

	m.sendList(client)
	m.armDay(client, s, time.Now())
}

// armDay programa el timer de JoinKeepTime del día actual y el timer de cambio de día (medianoche).
func (m *attendanceManager) armDay(client *network.Client, s *attendSession, from time.Time) {
	now := from.Local()
	dayStart := attendDayStart(now)
	nextDay := dayStart.AddDate(0, 0, 1)

	m.mu.Lock()
	if m.sessions[client] != s {
		m.mu.Unlock()
		return
	}
	s.dayStart = dayStart
	if now.Day() <= attendCycleDays && m.earnedDays(s.charID, attendMonthStart(now))[now.Day()-1] == 0 {
		s.keepTimer = time.AfterFunc(m.keep, func() { m.onKeepReached(client, s, dayStart) })
	}
	s.dayTimer = time.AfterFunc(time.Until(nextDay), func() { m.onDayChange(client, s) })
	m.mu.Unlock()
}

func (m *attendanceManager) onKeepReached(client *network.Client, s *attendSession, dayStart time.Time) {
	m.mu.Lock()
	active := m.sessions[client] == s && s.charID == client.CharacterID && s.dayStart.Equal(dayStart)
	m.mu.Unlock()
	if !active {
		return
	}
	repo := m.h.getProgRepo()
	if repo == nil {
		return
	}
	ret, err := repo.CheckAttendance(s.charID, dayStart)
	if err != nil || (ret != 0 && ret != -1111) {
		log.Printf("[World][Attendance] usp_Attendance_setCall failed for char %d (ret=%d, err=%v)", s.charID, ret, err)
		return
	}
	log.Printf("[World][%s] Attendance day %s earned by char %d after %v online",
		client.RemoteAddr(), dayStart.Format("2006-01-02"), s.charID, m.keep)
	_ = client.SendPacket(protocol.New_PROTO_NC_CHAR_EVENT_ATTENDANCE_CHECK_CMD())
	m.sendList(client)
}

func (m *attendanceManager) onDayChange(client *network.Client, s *attendSession) {
	m.mu.Lock()
	if m.sessions[client] != s {
		m.mu.Unlock()
		return
	}
	if s.keepTimer != nil {
		s.keepTimer.Stop()
		s.keepTimer = nil
	}
	prevMonth := s.dayStart.Month()
	m.mu.Unlock()

	now := time.Now().Local()
	if now.Month() != prevMonth {
		_ = client.SendPacket(protocol.New_PROTO_NC_CHER_EVENT_ATTENDANCE_CHANGE_START_CMD(attendMonthStart(now)))
	} else if now.Day() <= attendCycleDays {
		_ = client.SendPacket(protocol.New_PROTO_NC_CHAR_EVENT_ATTENDANCE_CHANGE_DAY_CMD(byte(now.Day() - 1)))
	}
	m.sendList(client)
	m.armDay(client, s, now)
}

func (s *attendSession) stop() {
	if s.keepTimer != nil {
		s.keepTimer.Stop()
		s.keepTimer = nil
	}
	if s.dayTimer != nil {
		s.dayTimer.Stop()
		s.dayTimer = nil
	}
}

// StopSession cancela los timers del cliente (desconexión o vuelta a selección de personaje).
func (m *attendanceManager) StopSession(client *network.Client) {
	m.mu.Lock()
	defer m.mu.Unlock()
	if s, ok := m.sessions[client]; ok {
		s.stop()
		delete(m.sessions, client)
	}
}

// grantItem entrega un ítem al Reward Inventory (nStorageType = 2) leído por Zone en PROTO_NC_ITEM_REWARDINVENOPEN_REQ.
func (m *attendanceManager) grantItem(charID int, itemID uint16, quantity int) error {
	if quantity <= 0 {
		quantity = 1
	}
	itemKey := m.itemKeySeq.Add(1)
	_, err := m.h.charRepo.CreateItemUseEmptyStorage(itemKey, charID, attendRewardStorage, int(itemID), quantity)
	return err
}

// Claim valida y cobra un premio (diario 1..28 o cofre AR_ID de AttendReward.shn).
func (m *attendanceManager) Claim(client *network.Client, index, rewardID byte) uint16 {
	repo := m.h.getProgRepo()
	if repo == nil || m.h.charRepo == nil {
		return attendErrFail
	}
	charID := client.CharacterID
	monthStart := attendMonthStart(time.Now())
	earned := m.earnedDays(charID, monthStart)

	var itemID uint16
	quantity := 1

	if rewardID >= 1 && rewardID <= attendCycleDays {
		if int(index) != int(rewardID)-1 {
			return attendErrFail
		}
		if earned[index] == 0 {
			return attendErrNotYet
		}
		d, ok := m.daily[int(rewardID)]
		if !ok {
			log.Printf("[World][Attendance] Día %d sin premio configurado en AttendanceReward.json", rewardID)
			return attendErrFail
		}
		itemID = m.h.dataStore.GetItemIDByInx(d.ItemInx)
		if itemID == 0 {
			log.Printf("[World][Attendance] ItemInx '%s' del día %d no existe en ItemInfo.shn", d.ItemInx, rewardID)
			return attendErrFail
		}
		quantity = d.Quantity
	} else {
		ms, ok := m.milestones[rewardID]
		if !ok {
			log.Printf("[World][Attendance] Hito %d sin premio configurado en AttendanceReward.json", rewardID)
			return attendErrFail
		}
		count := 0
		for _, v := range earned {
			count += int(v)
		}
		switch ms.Type {
		case "week": // semana N completa (7/7 días)
			week := ms.Count
			if week < 1 || week*7 > attendCycleDays {
				return attendErrFail
			}
			for i := (week - 1) * 7; i < week*7; i++ {
				if earned[i] == 0 {
					return attendErrNotYet
				}
			}
		case "days": // count días acumulados en el ciclo
			if count < ms.Count {
				return attendErrNotYet
			}
		default:
			return attendErrFail
		}
		itemID = m.h.dataStore.GetItemIDByInx(ms.ItemInx)
		if itemID == 0 {
			log.Printf("[World][Attendance] ItemInx '%s' del hito %d no existe en ItemInfo.shn", ms.ItemInx, rewardID)
			return attendErrFail
		}
		quantity = ms.Quantity
		if quantity <= 0 {
			quantity = 1
		}
	}

	ret, err := repo.SetAttendanceRewardAt(charID, monthStart, int(rewardID))
	if err != nil {
		log.Printf("[World][Attendance] usp_Attendance_setReward failed for char %d: %v", charID, err)
		return attendErrFail
	}
	if ret == -1111 {
		return attendErrDup
	}
	if ret != 0 {
		return attendErrFail
	}
	if err := m.grantItem(charID, itemID, quantity); err != nil {
		log.Printf("[World][Attendance] Entrega de ítem %d x%d falló para char %d (premio %d ya registrado): %v",
			itemID, quantity, charID, rewardID, err)
		return attendErrFail
	}
	log.Printf("[World][%s] Attendance reward %d (index %d) claimed by char %d -> item %d x%d en Reward Inventory",
		client.RemoteAddr(), rewardID, index, charID, itemID, quantity)
	return attendErrNone
}

// Interface guard: el repositorio de progresión expone las firmas usadas por la asistencia.
var _ interface {
	GetAttendance(int, time.Time, time.Time) ([]time.Time, error)
	GetAttendanceRewards(int, time.Time) ([]database.AttendanceRewardEntry, error)
} = (database.CharacterProgressionRepository)(nil)
