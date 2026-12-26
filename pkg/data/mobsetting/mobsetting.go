package mobsetting

import (
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"strings"
)

// ActionTrigger representa un vínculo condicional entre una condición del jugador/mundo y una acción ejecutada por ZoneService.
type ActionTrigger struct {
	ConditionID uint32 `json:"condition_id"`
	ActionID    uint32 `json:"action_id"`
}

// EntitySetting almacena la configuración de triggers para una entidad individual (Mob o NPC).
type EntitySetting struct {
	Entity   string          `json:"entity"`
	Triggers []ActionTrigger `json:"triggers"`
}

// Database mantiene en memoria el mapeo de triggers de interacción indexados por Mob o NPC.
type Database struct {
	Actions      map[string][]ActionTrigger
	actionsLower map[string][]ActionTrigger
}

func newDatabase(actions map[string][]ActionTrigger) *Database {
	lower := make(map[string][]ActionTrigger, len(actions))
	for k, v := range actions {
		lower[strings.ToLower(strings.TrimSpace(k))] = v
	}
	return &Database{
		Actions:      actions,
		actionsLower: lower,
	}
}

// LoadFromDir carga todos los archivos .json individuales desde el directorio especificado.
func LoadFromDir(dirPath string) (*Database, error) {
	entries, err := os.ReadDir(dirPath)
	if err != nil {
		return nil, fmt.Errorf("error leyendo directorio de mobsetting (%s): %w", dirPath, err)
	}

	actions := make(map[string][]ActionTrigger)

	for _, entry := range entries {
		if entry.IsDir() || !strings.HasSuffix(entry.Name(), ".json") {
			continue
		}

		fullPath := filepath.Join(dirPath, entry.Name())
		data, err := os.ReadFile(fullPath)
		if err != nil {
			return nil, fmt.Errorf("error leyendo archivo (%s): %w", fullPath, err)
		}

		var setting EntitySetting
		if err := json.Unmarshal(data, &setting); err != nil {
			return nil, fmt.Errorf("error parseando JSON (%s): %w", fullPath, err)
		}

		actions[setting.Entity] = setting.Triggers
	}

	return newDatabase(actions), nil
}

// LoadFromFile carga la base de datos ya sea desde un directorio o un archivo individual.
func LoadFromFile(path string) (*Database, error) {
	fi, err := os.Stat(path)
	if err != nil {
		return nil, fmt.Errorf("ruta no encontrada (%s): %w", path, err)
	}
	if fi.IsDir() {
		return LoadFromDir(path)
	}

	data, err := os.ReadFile(path)
	if err != nil {
		return nil, fmt.Errorf("error leyendo archivo (%s): %w", path, err)
	}

	var setting EntitySetting
	if err := json.Unmarshal(data, &setting); err == nil && setting.Entity != "" {
		return newDatabase(map[string][]ActionTrigger{
			setting.Entity: setting.Triggers,
		}), nil
	}

	// Fallback para mapa directo si fuera unificado
	var direct map[string][]ActionTrigger
	if err := json.Unmarshal(data, &direct); err == nil {
		return newDatabase(direct), nil
	}

	return nil, fmt.Errorf("formato no reconocido en (%s)", path)
}

// GetTriggers devuelve la lista de triggers de interacción asociados al mob o NPC indicado (case-insensitive).
func (db *Database) GetTriggers(name string) []ActionTrigger {
	if db == nil {
		return nil
	}
	if triggers, ok := db.Actions[name]; ok {
		return triggers
	}
	low := strings.ToLower(strings.TrimSpace(name))
	if db.actionsLower != nil {
		if triggers, ok := db.actionsLower[low]; ok {
			return triggers
		}
	}
	for k, v := range db.Actions {
		if strings.EqualFold(k, name) {
			return v
		}
	}
	return nil
}

// HasTriggers indica si el mob o NPC posee al menos un trigger de acción registrado (case-insensitive).
func (db *Database) HasTriggers(name string) bool {
	return len(db.GetTriggers(name)) > 0
}

// TotalEntities devuelve la cantidad total de mobs y NPCs con triggers configurados.
func (db *Database) TotalEntities() int {
	return len(db.Actions)
}

// TotalTriggers devuelve la cantidad total de registros Condition->Action en todo el juego.
func (db *Database) TotalTriggers() int {
	count := 0
	for _, triggers := range db.Actions {
		count += len(triggers)
	}
	return count
}
