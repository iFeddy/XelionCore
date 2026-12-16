package database

import "fmt"

// MonsterpediaEntry representa un monstruo visto/derrotado por cuenta en tMonsterpedia.
type MonsterpediaEntry struct {
	MobID     uint16 `json:"mobId"`
	KillCount uint32 `json:"killCount"`
}

// MonsterpediaRepository define las operaciones de persistencia de la Monstruopedia por cuenta.
type MonsterpediaRepository interface {
	GetMonsterpediaByUser(userNo int) ([]MonsterpediaEntry, error)
	RecordMonsterpediaSeen(userNo int, mobID uint16, killDelta uint32) error
}

// GetMonsterpediaByUser recupera los monstruos vistos por la cuenta invocando usp_Monsterpedia_GetByUser.
func (r *MySQLCharacterRepository) GetMonsterpediaByUser(userNo int) ([]MonsterpediaEntry, error) {
	rows, err := r.db.Query("CALL usp_Monsterpedia_GetByUser(?)", userNo)
	if err != nil {
		return nil, fmt.Errorf("error calling usp_Monsterpedia_GetByUser(%d): %w", userNo, err)
	}
	defer rows.Close()

	entries := make([]MonsterpediaEntry, 0)
	for rows.Next() {
		var e MonsterpediaEntry
		if err := rows.Scan(&e.MobID, &e.KillCount); err != nil {
			return nil, fmt.Errorf("error scanning usp_Monsterpedia_GetByUser: %w", err)
		}
		entries = append(entries, e)
	}
	return entries, nil
}

// RecordMonsterpediaSeen registra o incrementa un monstruo visto/derrotado por cuenta invocando usp_Monsterpedia_RecordSeen.
func (r *MySQLCharacterRepository) RecordMonsterpediaSeen(userNo int, mobID uint16, killDelta uint32) error {
	_, err := r.db.Exec("CALL usp_Monsterpedia_RecordSeen(?, ?, ?)", userNo, mobID, killDelta)
	if err != nil {
		return fmt.Errorf("error calling usp_Monsterpedia_RecordSeen(%d, %d, %d): %w", userNo, mobID, killDelta, err)
	}
	return nil
}
