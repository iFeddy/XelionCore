package mobroam

import (
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"strings"
)

// Waypoint representa una coordenada geográfica en la ruta de patrullaje.
type Waypoint struct {
	ID int `json:"id"`
	X  int `json:"x"`
	Y  int `json:"y"`
}

// Route almacena la secuencia ordenada de waypoints y el comportamiento de ciclo ("rotate" o "return").
type Route struct {
	Route       string     `json:"route"`
	LoopMode    string     `json:"loop_mode"`
	TotalPoints int        `json:"total_points"`
	Points      []Waypoint `json:"points"`
}

// Database mantiene en memoria todas las rutas de patrullaje indexadas para ZoneService.
type Database struct {
	Routes      map[string]Route
	routesLower map[string]Route
}

func newDatabase(routes map[string]Route) *Database {
	lower := make(map[string]Route, len(routes))
	for k, v := range routes {
		lower[strings.ToLower(strings.TrimSpace(k))] = v
	}
	return &Database{
		Routes:      routes,
		routesLower: lower,
	}
}

// LoadFromDir carga y deserializa todas las rutas desde archivos JSON individuales en data/MobRoam.
func LoadFromDir(dirPath string) (*Database, error) {
	entries, err := os.ReadDir(dirPath)
	if err != nil {
		return nil, fmt.Errorf("error leyendo directorio de rutas (%s): %w", dirPath, err)
	}

	routes := make(map[string]Route)

	for _, entry := range entries {
		if entry.IsDir() || !strings.HasSuffix(entry.Name(), ".json") {
			continue
		}

		fullPath := filepath.Join(dirPath, entry.Name())
		data, err := os.ReadFile(fullPath)
		if err != nil {
			return nil, fmt.Errorf("error leyendo archivo de ruta (%s): %w", fullPath, err)
		}

		var r Route
		if err := json.Unmarshal(data, &r); err != nil {
			return nil, fmt.Errorf("error parseando JSON de ruta (%s): %w", fullPath, err)
		}

		routeName := r.Route
		if routeName == "" {
			routeName = strings.TrimSuffix(entry.Name(), ".json")
		}
		routes[routeName] = r
	}

	return newDatabase(routes), nil
}

// LoadFromFile carga y deserializa la base de datos de rutas desde un directorio o archivo.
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
		return nil, fmt.Errorf("error leyendo archivo mob_roam (%s): %w", path, err)
	}

	var single Route
	if err := json.Unmarshal(data, &single); err == nil && single.Route != "" {
		return newDatabase(map[string]Route{single.Route: single}), nil
	}

	// Fallback por si fuera un mapa unificado
	routes := make(map[string]Route)
	if err := json.Unmarshal(data, &routes); err != nil {
		return nil, fmt.Errorf("error parseando JSON mob_roam (%s): %w", path, err)
	}

	return newDatabase(routes), nil
}

// GetRoute busca una ruta de patrullaje por su nombre técnico (case-insensitive, ej: "AdlThornR01", "GB_Waitress01").
func (db *Database) GetRoute(name string) (*Route, bool) {
	if db == nil {
		return nil, false
	}
	if r, ok := db.Routes[name]; ok {
		return &r, true
	}
	low := strings.ToLower(strings.TrimSpace(name))
	if db.routesLower != nil {
		if r, ok := db.routesLower[low]; ok {
			return &r, true
		}
	}
	for k, v := range db.Routes {
		if strings.EqualFold(k, name) {
			cp := v
			return &cp, true
		}
	}
	return nil, false
}
