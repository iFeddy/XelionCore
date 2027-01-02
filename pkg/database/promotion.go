package database

import (
	"sync"
	"time"
)

// PromotionRepository expone los 3 Stored Procedures oficiales de Dept 40 (NC_PROMOTION):
// p_IsPromotionUser, p_Promotion_Get y p_Promotion_Set.
type PromotionRepository interface {
	IsPromotionUser(userNo int) (bool, error)
	GetPromotion(charNo int, promotionType byte, step byte) (int, time.Time, error)
	SetPromotion(charNo int, promotionType byte, step byte, count int) error
}

// ============================================================================
// MySQLCharacterRepository — CALL p_IsPromotionUser / p_Promotion_Get / p_Promotion_Set
// ============================================================================

func (r *MySQLCharacterRepository) IsPromotionUser(userNo int) (bool, error) {
	var isPromo int
	var ret int
	err := r.db.QueryRow("CALL p_IsPromotionUser(?, @out_bIsPromotion, @out_nRet)", userNo).Scan(&isPromo, &ret)
	if err != nil {
		return false, err
	}
	return isPromo != 0 && ret == 0, nil
}

func (r *MySQLCharacterRepository) GetPromotion(charNo int, promotionType byte, step byte) (int, time.Time, error) {
	var count int
	var rawDate any
	err := r.db.QueryRow("CALL p_Promotion_Get(?, ?, ?, @out_nCount, @out_dDate)", charNo, promotionType, step).Scan(&count, &rawDate)
	if err != nil {
		return 0, time.Time{}, err
	}
	return count, parseDateTime(rawDate), nil
}

func (r *MySQLCharacterRepository) SetPromotion(charNo int, promotionType byte, step byte, count int) error {
	var ret int
	return r.db.QueryRow("CALL p_Promotion_Set(?, ?, ?, ?, @out_nRet)", charNo, promotionType, step, count).Scan(&ret)
}

// ============================================================================
// MemoryCharacterRepository — Emulación in-memory 1:1 de tCharacterTitle (nType >= 250)
// ============================================================================

type memPromoKey struct {
	charNo    int
	promoType byte
	step      byte
}

type memPromoEntry struct {
	count int
	date  time.Time
}

var (
	memPromoMu    sync.RWMutex
	memPromoStore = make(map[*MemoryCharacterRepository]map[memPromoKey]memPromoEntry)
)

func (r *MemoryCharacterRepository) IsPromotionUser(userNo int) (bool, error) {
	chars, err := r.GetCharactersByAccount(userNo)
	if err != nil {
		return false, err
	}
	charSet := make(map[int]bool, len(chars))
	for _, c := range chars {
		if c != nil {
			charSet[c.ID] = true
		}
	}
	memPromoMu.RLock()
	defer memPromoMu.RUnlock()
	m := memPromoStore[r]
	for k := range m {
		if charSet[k.charNo] {
			return true, nil
		}
	}
	return false, nil
}

func (r *MemoryCharacterRepository) GetPromotion(charNo int, promotionType byte, step byte) (int, time.Time, error) {
	memPromoMu.RLock()
	defer memPromoMu.RUnlock()
	if m := memPromoStore[r]; m != nil {
		if e, ok := m[memPromoKey{charNo: charNo, promoType: promotionType, step: step}]; ok {
			return e.count, e.date, nil
		}
	}
	return 0, time.Time{}, nil
}

func (r *MemoryCharacterRepository) SetPromotion(charNo int, promotionType byte, step byte, count int) error {
	memPromoMu.Lock()
	defer memPromoMu.Unlock()
	m := memPromoStore[r]
	if m == nil {
		m = make(map[memPromoKey]memPromoEntry)
		memPromoStore[r] = m
	}
	m[memPromoKey{charNo: charNo, promoType: promotionType, step: step}] = memPromoEntry{
		count: count,
		date:  time.Now(),
	}
	return nil
}
