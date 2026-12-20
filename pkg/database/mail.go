package database

import (
	"database/sql"
	"fmt"
	"sort"
	"time"
)

// Mail representa un mensaje del sistema de Mailbox (dept 0x36, tabla tMail).
type Mail struct {
	ID             uint32
	SenderCharNo   int
	SenderName     string
	ReceiverCharNo int
	ReceiverName   string
	Subject        string
	Body           string
	Money          int64
	ItemID         uint16
	ItemLot        int32
	ItemUpgrade    uint8
	IsRead         bool
	IsGift         bool
	CreatedAt      time.Time
}

// -----------------------------------------------------------------------------
// MySQLCharacterRepository — 100% Stored Procedures (database/procedures_character.sql)
// -----------------------------------------------------------------------------

func (r *MySQLCharacterRepository) ListMails(charNo int, giftOnly bool) ([]*Mail, error) {
	giftVal := 0
	if giftOnly {
		giftVal = 1
	}
	rows, err := r.db.Query("CALL usp_Mail_List(?, ?)", charNo, giftVal)
	if err != nil {
		return nil, fmt.Errorf("CALL usp_Mail_List(%d): %w", charNo, err)
	}
	defer rows.Close()

	var out []*Mail
	for rows.Next() {
		m := &Mail{}
		var isRead, isGift int
		if err := rows.Scan(
			&m.ID, &m.SenderCharNo, &m.SenderName, &m.ReceiverCharNo, &m.ReceiverName,
			&m.Subject, &m.Body, &m.Money, &m.ItemID, &m.ItemLot, &m.ItemUpgrade,
			&isRead, &isGift, &m.CreatedAt,
		); err != nil {
			return nil, err
		}
		m.IsRead = isRead != 0
		m.IsGift = isGift != 0
		out = append(out, m)
	}
	return out, rows.Err()
}

func (r *MySQLCharacterRepository) GetMail(mailID uint32, receiverCharNo int) (*Mail, error) {
	m := &Mail{}
	var isRead, isGift int
	err := r.db.QueryRow("CALL usp_Mail_Get(?, ?)", mailID, receiverCharNo).Scan(
		&m.ID, &m.SenderCharNo, &m.SenderName, &m.ReceiverCharNo, &m.ReceiverName,
		&m.Subject, &m.Body, &m.Money, &m.ItemID, &m.ItemLot, &m.ItemUpgrade,
		&isRead, &isGift, &m.CreatedAt,
	)
	if err == sql.ErrNoRows {
		return nil, nil
	}
	if err != nil {
		return nil, fmt.Errorf("CALL usp_Mail_Get(%d): %w", mailID, err)
	}
	m.IsRead = isRead != 0
	m.IsGift = isGift != 0
	return m, nil
}

func (r *MySQLCharacterRepository) SendMail(m *Mail) (uint32, error) {
	if m == nil {
		return 0, fmt.Errorf("nil mail")
	}
	isGift := 0
	if m.IsGift {
		isGift = 1
	}
	var id uint32
	err := r.db.QueryRow(
		"CALL usp_Mail_Send(?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?)",
		m.SenderCharNo, m.SenderName, m.ReceiverCharNo, m.ReceiverName,
		m.Subject, m.Body, m.Money, m.ItemID, m.ItemLot, m.ItemUpgrade, isGift,
	).Scan(&id)
	if err != nil {
		return 0, fmt.Errorf("CALL usp_Mail_Send: %w", err)
	}
	m.ID = id
	m.CreatedAt = time.Now()
	return m.ID, nil
}

func (r *MySQLCharacterRepository) MarkMailRead(mailID uint32, receiverCharNo int) error {
	_, err := r.db.Exec("CALL usp_Mail_MarkRead(?, ?)", mailID, receiverCharNo)
	return err
}

func (r *MySQLCharacterRepository) ClaimMailAttachments(mailID uint32, receiverCharNo int, claimMoney, claimItem bool) error {
	if !claimMoney && !claimItem {
		return fmt.Errorf("nothing to claim")
	}
	cMoney, cItem := 0, 0
	if claimMoney {
		cMoney = 1
	}
	if claimItem {
		cItem = 1
	}
	// Actualización condicional atómica para impedir doble reclamo concurrente
	res, err := r.db.Exec(
		`UPDATE tMail
		 SET nMoney       = IF(? <> 0, 0, nMoney),
		     nItemID      = IF(? <> 0, 0, nItemID),
		     nItemLot     = IF(? <> 0, 0, nItemLot),
		     nItemUpgrade = IF(? <> 0, 0, nItemUpgrade),
		     bIsRead      = 1
		 WHERE nMailNo = ? AND nReceiverCharNo = ?
		   AND (? = 0 OR nMoney > 0)
		   AND (? = 0 OR nItemID > 0)`,
		cMoney, cItem, cItem, cItem, mailID, receiverCharNo, cMoney, cItem,
	)
	if err != nil {
		return err
	}
	if n, _ := res.RowsAffected(); n == 0 {
		return fmt.Errorf("mail attachments already claimed")
	}
	return nil
}

func (r *MySQLCharacterRepository) DeleteMail(mailID uint32, receiverCharNo int) error {
	_, err := r.db.Exec("CALL usp_Mail_Delete(?, ?)", mailID, receiverCharNo)
	return err
}

func (r *MySQLCharacterRepository) CountUnreadMails(charNo int) (int, error) {
	var cnt int
	err := r.db.QueryRow("CALL usp_Mail_CountUnread(?)", charNo).Scan(&cnt)
	return cnt, err
}

// -----------------------------------------------------------------------------
// MemoryCharacterRepository — implementación en memoria para tests unitarios
// -----------------------------------------------------------------------------

func (r *MemoryCharacterRepository) ListMails(charNo int, giftOnly bool) ([]*Mail, error) {
	r.mu.RLock()
	defer r.mu.RUnlock()
	var out []*Mail
	for _, m := range r.mails {
		if m != nil && m.ReceiverCharNo == charNo && m.IsGift == giftOnly {
			cp := *m
			out = append(out, &cp)
		}
	}
	sort.Slice(out, func(i, j int) bool { return out[i].ID > out[j].ID })
	return out, nil
}

func (r *MemoryCharacterRepository) GetMail(mailID uint32, receiverCharNo int) (*Mail, error) {
	r.mu.RLock()
	defer r.mu.RUnlock()
	if r.mails == nil {
		return nil, nil
	}
	m, ok := r.mails[mailID]
	if !ok || m == nil || m.ReceiverCharNo != receiverCharNo {
		return nil, nil
	}
	cp := *m
	return &cp, nil
}

func (r *MemoryCharacterRepository) SendMail(m *Mail) (uint32, error) {
	r.mu.Lock()
	defer r.mu.Unlock()
	if m == nil {
		return 0, fmt.Errorf("nil mail")
	}
	if r.mails == nil {
		r.mails = make(map[uint32]*Mail)
	}
	r.nextMailID++
	cp := *m
	cp.ID = r.nextMailID
	if cp.CreatedAt.IsZero() {
		cp.CreatedAt = time.Now()
	}
	r.mails[cp.ID] = &cp
	m.ID = cp.ID
	m.CreatedAt = cp.CreatedAt
	return cp.ID, nil
}

func (r *MemoryCharacterRepository) MarkMailRead(mailID uint32, receiverCharNo int) error {
	r.mu.Lock()
	defer r.mu.Unlock()
	if m := r.mails[mailID]; m != nil && m.ReceiverCharNo == receiverCharNo {
		m.IsRead = true
	}
	return nil
}

func (r *MemoryCharacterRepository) ClaimMailAttachments(mailID uint32, receiverCharNo int, claimMoney, claimItem bool) error {
	r.mu.Lock()
	defer r.mu.Unlock()
	m := r.mails[mailID]
	if m == nil || m.ReceiverCharNo != receiverCharNo {
		return fmt.Errorf("mail not found")
	}
	if (claimMoney && m.Money <= 0) || (claimItem && m.ItemID == 0) || (!claimMoney && !claimItem) {
		return fmt.Errorf("mail attachments already claimed")
	}
	if claimMoney {
		m.Money = 0
	}
	if claimItem {
		m.ItemID = 0
		m.ItemLot = 0
		m.ItemUpgrade = 0
	}
	m.IsRead = true
	return nil
}

func (r *MemoryCharacterRepository) DeleteMail(mailID uint32, receiverCharNo int) error {
	r.mu.Lock()
	defer r.mu.Unlock()
	if m := r.mails[mailID]; m != nil && m.ReceiverCharNo == receiverCharNo {
		delete(r.mails, mailID)
	}
	return nil
}

func (r *MemoryCharacterRepository) CountUnreadMails(charNo int) (int, error) {
	r.mu.RLock()
	defer r.mu.RUnlock()
	cnt := 0
	for _, m := range r.mails {
		if m != nil && m.ReceiverCharNo == charNo && !m.IsRead {
			cnt++
		}
	}
	return cnt, nil
}
