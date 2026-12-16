package database

import (
	"database/sql"
	"errors"
	"fmt"
	"sort"
	"strings"
	"time"
)

// StoreCategory modela una categoría de tShopCategory.
type StoreCategory struct {
	ID        int    `json:"id"`
	Name      string `json:"name"`
	SortOrder int    `json:"sortOrder"`
	HasBadge  bool   `json:"hasBadge"`
}

// StoreItem modela un producto activo de tShopItem.
type StoreItem struct {
	ID                       int      `json:"id"`
	CategoryID               int      `json:"categoryId"`
	GoodsNo                  uint32   `json:"goodsNo"`
	ItemInx                  string   `json:"itemInx"`
	Quantity                 int      `json:"quantity"`
	Tags                     []string `json:"tags"`
	PriceXelionCoins         int      `json:"priceXelionCoins"`
	OriginalPriceXelionCoins int      `json:"originalPriceXelionCoins"`
	PriceSlimeCoins          int      `json:"priceSlimeCoins"`
	OriginalPriceSlimeCoins  int      `json:"originalPriceSlimeCoins"`
	DiscountPct              int      `json:"discountPct"`
	IsNew                    bool     `json:"isNew"`
	ImagePath                string   `json:"imagePath"`
	Stock                    int      `json:"stock"`
	MaxPerAccount            int      `json:"maxPerAccount"`
	SortOrder                int      `json:"sortOrder"`
	SalesCount               int      `json:"salesCount"`
}

// StoreBalances modela las dos monedas de cuenta en tUser (sXelionCoins y sSlimeCoins).
type StoreBalances struct {
	XelionCoins int `json:"xelionCoins"`
	SlimeCoins  int `json:"slimeCoins"`
}

// StorePurchaseRequest encapsula una compra/regalo desde la UI del Item Mall.
type StorePurchaseRequest struct {
	UserNo         int
	CharNo         int
	ShopItemID     int
	Currency       string // "XelionCoins" o "SlimeCoins"
	Mode           string // "buy" o "gift"
	TargetCharName string
	IP             string
}

// StorePurchaseResult es el resultado de una transacción atómica de compra.
type StorePurchaseResult struct {
	OK             bool   `json:"ok"`
	Message        string `json:"message"`
	Highlight      string `json:"highlight,omitempty"`
	ShopItemID     int    `json:"shopItemId"`
	GoodsNo        uint32 `json:"goodsNo"`
	XelionCoins    int    `json:"xelionCoins"`
	SlimeCoins     int    `json:"slimeCoins"`
	Stock          int    `json:"stock"`
}

// StoreGiftRecipient contiene datos públicos de verificación del destinatario de un regalo.
type StoreGiftRecipient struct {
	Found     bool   `json:"found"`
	CharName  string `json:"charName"`
	Level     int    `json:"level"`
	ClassID   int    `json:"classId"`
	ClassName string `json:"className"`
	Message   string `json:"message,omitempty"`
	Highlight string `json:"highlight,omitempty"`
}

// StoreHistoryEntry representa un movimiento registrado en tItemShopLog para mostrar en la UI.
type StoreHistoryEntry struct {
	ID             int    `json:"id"`
	ItemInx        string `json:"itemInx"`
	Quantity       int    `json:"quantity"`
	Currency       string `json:"currency"`
	PricePaid      int    `json:"pricePaid"`
	BalanceAfter   int    `json:"balanceAfter"`
	Mode           string `json:"mode"`
	TargetCharName string `json:"targetCharName"`
	CreatedAt      string `json:"createdAt"`
}

// StoreLimitedItem modela un objeto o buff de tiempo limitado del personaje (tItemOptions 517/518 o tCharacterChargedBuffer).
type StoreLimitedItem struct {
	Key       int64  `json:"key"`
	ItemID    int    `json:"itemId"`
	Location  string `json:"location"`
	StartDate string `json:"startDate"`
	EndDate   string `json:"endDate"`
	Expired   bool   `json:"expired"`
	sortUnix  int64
}

// StoreRepository expone el acceso al Item Mall en MySQL (tShopCategory, tShopItem, tItemShopLog, tUser, tChargeItem).
type StoreRepository interface {
	GetStoreBalances(userNo int) (StoreBalances, error)
	GetStoreCatalog() ([]StoreCategory, []StoreItem, error)
	LookupGiftRecipient(charName string) (*StoreGiftRecipient, error)
	GetStoreHistory(userNo int, limit int) ([]StoreHistoryEntry, error)
	GetLimitedItems(charNo int) ([]StoreLimitedItem, error)
	PurchaseStoreItem(req StorePurchaseRequest) (*StorePurchaseResult, error)
}

var (
	ErrStoreItemNotFound     = errors.New("el artículo no existe o no está disponible")
	ErrStoreInvalidCurrency  = errors.New("moneda no habilitada para este artículo")
	ErrStoreInsufficientCoin = errors.New("saldo insuficiente")
	ErrStoreOutOfStock       = errors.New("artículo sin stock")
	ErrStoreAccountLimit     = errors.New("alcanzaste el límite de compras por cuenta")
	ErrStoreGiftTargetNotFnd = errors.New("el personaje destinatario no existe")
)

// GetStoreBalances lee sXelionCoins y sSlimeCoins desde tUser.
func (r *MySQLAccountRepository) GetStoreBalances(userNo int) (StoreBalances, error) {
	var bal StoreBalances
	err := r.db.QueryRow(
		"SELECT COALESCE(sXelionCoins, 0), COALESCE(sSlimeCoins, 0) FROM tUser WHERE nUserNo = ?",
		userNo,
	).Scan(&bal.XelionCoins, &bal.SlimeCoins)
	if err != nil {
		if err == sql.ErrNoRows {
			return StoreBalances{}, nil
		}
		return StoreBalances{}, fmt.Errorf("GetStoreBalances failed: %w", err)
	}
	return bal, nil
}

// GetStoreCatalog retorna las categorías y artículos activos de tShopCategory y tShopItem.
func (r *MySQLAccountRepository) GetStoreCatalog() ([]StoreCategory, []StoreItem, error) {
	catRows, err := r.db.Query(`
		SELECT nCategoryID, sName, nSortOrder, bHasBadge
		FROM tShopCategory
		WHERE bActive = 1
		ORDER BY nSortOrder ASC, nCategoryID ASC
	`)
	if err != nil {
		return nil, nil, fmt.Errorf("query tShopCategory failed: %w", err)
	}
	defer catRows.Close()

	categories := make([]StoreCategory, 0)
	for catRows.Next() {
		var c StoreCategory
		var hasBadge int
		if err := catRows.Scan(&c.ID, &c.Name, &c.SortOrder, &hasBadge); err != nil {
			return nil, nil, err
		}
		c.HasBadge = hasBadge != 0
		categories = append(categories, c)
	}

	itemRows, err := r.db.Query(`
		SELECT i.nShopItemID, i.nCategoryID, i.nGoodsNo, i.sItemInx, i.nQuantity, i.sTags,
		       i.nPriceXelionCoins, i.nOriginalPriceXelionCoins,
		       i.nPriceSlimeCoins, i.nOriginalPriceSlimeCoins,
		       i.nDiscountPct, i.bIsNew, i.sImagePath, i.nStock, i.nMaxPerAccount, i.nSortOrder,
		       COALESCE(s.nSales, 0)
		FROM tShopItem i
		LEFT JOIN (
			SELECT nShopItemID, COUNT(*) AS nSales
			FROM tItemShopLog
			GROUP BY nShopItemID
		) s ON s.nShopItemID = i.nShopItemID
		WHERE i.bActive = 1
		  AND (i.dStartAt IS NULL OR i.dStartAt <= NOW())
		  AND (i.dEndAt IS NULL OR i.dEndAt >= NOW())
		ORDER BY i.nSortOrder ASC, i.nShopItemID ASC
	`)
	if err != nil {
		return nil, nil, fmt.Errorf("query tShopItem failed: %w", err)
	}
	defer itemRows.Close()

	items := make([]StoreItem, 0)
	for itemRows.Next() {
		var it StoreItem
		var tagsCSV string
		var isNew int
		if err := itemRows.Scan(
			&it.ID, &it.CategoryID, &it.GoodsNo, &it.ItemInx, &it.Quantity, &tagsCSV,
			&it.PriceXelionCoins, &it.OriginalPriceXelionCoins,
			&it.PriceSlimeCoins, &it.OriginalPriceSlimeCoins,
			&it.DiscountPct, &isNew, &it.ImagePath, &it.Stock, &it.MaxPerAccount, &it.SortOrder,
			&it.SalesCount,
		); err != nil {
			return nil, nil, err
		}
		it.IsNew = isNew != 0
		it.Tags = make([]string, 0)
		for _, part := range strings.Split(tagsCSV, ",") {
			if t := strings.TrimSpace(part); t != "" {
				it.Tags = append(it.Tags, t)
			}
		}
		items = append(items, it)
	}

	return categories, items, nil
}

// fiestaClassName devuelve el nombre oficial de clase según tCharacterShape.nClass (1..27).
func fiestaClassName(classID int) string {
	switch classID {
	case 1:
		return "Fighter"
	case 2:
		return "Clever Fighter"
	case 3:
		return "Warrior"
	case 4:
		return "Gladiator"
	case 5:
		return "Knight"
	case 6:
		return "Cleric"
	case 7:
		return "High Cleric"
	case 8:
		return "Paladin"
	case 9:
		return "Holy Knight"
	case 10:
		return "Guardian"
	case 11:
		return "Archer"
	case 12:
		return "Hawk Archer"
	case 13:
		return "Scout"
	case 14:
		return "Sharp Shooter"
	case 15:
		return "Ranger"
	case 16:
		return "Mage"
	case 17:
		return "Wiz Mage"
	case 18:
		return "Enchanter"
	case 19:
		return "Warlock"
	case 20:
		return "Wizard"
	case 21:
		return "Trickster"
	case 22:
		return "Gambit"
	case 23:
		return "Renegade"
	case 24:
		return "Specter"
	case 25:
		return "Reaper"
	case 26:
		return "Crusader"
	case 27:
		return "Templar"
	default:
		return "Aventurero"
	}
}

// LookupGiftRecipient busca un personaje activo en tCharacter + tCharacterShape para doble verificación de regalo.
func (r *MySQLAccountRepository) LookupGiftRecipient(charName string) (*StoreGiftRecipient, error) {
	name := strings.TrimSpace(charName)
	if name == "" {
		return &StoreGiftRecipient{
			Found:   false,
			Message: "Ingresá el nombre del personaje destinatario.",
		}, nil
	}

	var exactName string
	var level int
	var classID int
	err := r.db.QueryRow(`
		SELECT c.sID, c.nLevel, COALESCE(s.nClass, 0)
		FROM tCharacter c
		LEFT JOIN tCharacterShape s ON s.nCharNo = c.nCharNo
		WHERE c.sID = ? AND c.bDeleted = 0
		LIMIT 1
	`, name).Scan(&exactName, &level, &classID)
	if err != nil {
		if err == sql.ErrNoRows {
			return &StoreGiftRecipient{
				Found:     false,
				Message:   fmt.Sprintf("No encontramos al personaje %s. Revisá el nombre e intentá nuevamente.", name),
				Highlight: name,
			}, nil
		}
		return nil, err
	}

	return &StoreGiftRecipient{
		Found:     true,
		CharName:  exactName,
		Level:     level,
		ClassID:   classID,
		ClassName: fiestaClassName(classID),
	}, nil
}

// GetStoreHistory devuelve los últimos movimientos (compras y regalos) de la cuenta desde tItemShopLog.
func (r *MySQLAccountRepository) GetStoreHistory(userNo int, limit int) ([]StoreHistoryEntry, error) {
	if userNo <= 0 {
		return []StoreHistoryEntry{}, nil
	}
	if limit <= 0 || limit > 100 {
		limit = 50
	}

	rows, err := r.db.Query(`
		SELECT nLogID, sItemInx, nQuantity, sCurrency, nPricePaid, nBalanceAfter,
		       sMode, COALESCE(sTargetCharName, ''), dCreatedAt
		FROM tItemShopLog
		WHERE nUserNo = ?
		ORDER BY nLogID DESC
		LIMIT ?
	`, userNo, limit)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	entries := make([]StoreHistoryEntry, 0)
	for rows.Next() {
		var e StoreHistoryEntry
		var createdAt time.Time
		if err := rows.Scan(
			&e.ID, &e.ItemInx, &e.Quantity, &e.Currency,
			&e.PricePaid, &e.BalanceAfter, &e.Mode, &e.TargetCharName, &createdAt,
		); err != nil {
			return nil, err
		}
		e.CreatedAt = createdAt.Format("02/01/2006 15:04")
		entries = append(entries, e)
	}
	return entries, nil
}

// unpackShineDateTime decodifica el bitfield ShineDateTime (inverso de PackShineDateTime).
func unpackShineDateTime(v uint32) (time.Time, bool) {
	if v == 0 || v == 0xFFFFFFFF {
		return time.Time{}, false
	}
	year := int(v&0xFF) + 2000
	month := int((v >> 8) & 0x1F)
	day := int((v >> 13) & 0x3F)
	hour := int((v >> 19) & 0x3F)
	minute := int((v >> 25) & 0x7F)
	if year < 2000 || year > 2200 || month < 1 || month > 12 || day < 1 || day > 31 || hour > 23 || minute > 59 {
		return time.Time{}, false
	}
	return time.Date(year, time.Month(month), day, hour, minute, 0, 0, time.Local), true
}

func storageTypeLabel(st int) string {
	switch st {
	case 8:
		return "Equipado"
	case 9:
		return "Inventario"
	case 10:
		return "Depósito"
	default:
		return "Objeto"
	}
}

// GetLimitedItems devuelve los objetos con tiempo limitado del personaje (tItem + tItemOptions 517/518 y tCharacterChargedBuffer).
func (r *MySQLAccountRepository) GetLimitedItems(charNo int) ([]StoreLimitedItem, error) {
	if charNo <= 0 {
		return []StoreLimitedItem{}, nil
	}

	now := time.Now()
	items := make([]StoreLimitedItem, 0)

	// 1. Ítems en tItem con fecha de expiración en tItemOptions (517 = UseableDateTime, 518 = DeleteDateTime)
	rows, err := r.db.Query(`
		SELECT i.nItemKey, i.nItemID, i.nStorageType, i.dDate, MAX(o.nOptionData) AS rawExp
		FROM tItem i
		JOIN tItemOptions o ON o.nItemKey = i.nItemKey
		WHERE i.nOwner = ?
		  AND o.nOptionType IN (517, 518)
		  AND o.nOptionData > 0
		  AND o.nOptionData < 4294967295
		GROUP BY i.nItemKey, i.nItemID, i.nStorageType, i.dDate
	`, charNo)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	for rows.Next() {
		var key int64
		var itemID, storageType int
		var dDate sql.NullTime
		var rawExp uint32
		if err := rows.Scan(&key, &itemID, &storageType, &dDate, &rawExp); err != nil {
			return nil, err
		}
		endTime, ok := unpackShineDateTime(rawExp)
		if !ok {
			continue
		}
		startStr := ""
		if dDate.Valid && !dDate.Time.IsZero() {
			startStr = dDate.Time.Format("02/01/2006 15:04")
		}
		items = append(items, StoreLimitedItem{
			Key:       key,
			ItemID:    itemID,
			Location:  storageTypeLabel(storageType),
			StartDate: startStr,
			EndDate:   endTime.Format("02/01/2006 15:04"),
			Expired:   endTime.Before(now),
			sortUnix:  endTime.Unix(),
		})
	}

	// 2. Buffs pagos activos con fecha límite en tCharacterChargedBuffer
	bRows, bErr := r.db.Query(`
		SELECT nNo, nID, dUseDate, dEndDate
		FROM tCharacterChargedBuffer
		WHERE nCharNo = ? AND dEndDate IS NOT NULL
	`, charNo)
	if bErr == nil {
		defer bRows.Close()
		for bRows.Next() {
			var nNo int64
			var itemID int
			var useDate, endDate sql.NullTime
			if err := bRows.Scan(&nNo, &itemID, &useDate, &endDate); err != nil {
				continue
			}
			if !endDate.Valid || endDate.Time.IsZero() {
				continue
			}
			startStr := ""
			if useDate.Valid && !useDate.Time.IsZero() {
				startStr = useDate.Time.Format("02/01/2006 15:04")
			}
			items = append(items, StoreLimitedItem{
				Key:       -nNo,
				ItemID:    itemID,
				Location:  "Buff activo",
				StartDate: startStr,
				EndDate:   endDate.Time.Format("02/01/2006 15:04"),
				Expired:   endDate.Time.Before(now),
				sortUnix:  endDate.Time.Unix(),
			})
		}
	}

	sort.Slice(items, func(i, j int) bool {
		return items[i].sortUnix < items[j].sortUnix
	})

	return items, nil
}

// PurchaseStoreItem ejecuta una compra atómica (descuenta moneda en tUser, resta stock,
// acredita nGoodsNo en tChargeItem y registra auditoría en tItemShopLog).
func (r *MySQLAccountRepository) PurchaseStoreItem(req StorePurchaseRequest) (*StorePurchaseResult, error) {
	if req.UserNo <= 0 || req.ShopItemID <= 0 {
		return nil, ErrStoreItemNotFound
	}
	mode := strings.ToLower(strings.TrimSpace(req.Mode))
	if mode != "gift" {
		mode = "buy"
	}

	currency := strings.TrimSpace(req.Currency)
	switch strings.ToLower(currency) {
	case "xelioncoins", "xc":
		currency = "XelionCoins"
	case "slimecoins", "sc", "slime":
		currency = "SlimeCoins"
	default:
		return nil, ErrStoreInvalidCurrency
	}

	tx, err := r.db.Begin()
	if err != nil {
		return nil, fmt.Errorf("begin shop tx failed: %w", err)
	}
	defer func() { _ = tx.Rollback() }()

	// 1. Bloquear y validar artículo en tShopItem
	var goodsNo uint32
	var itemInx string
	var quantity, priceXC, priceSC, stock, maxPerAcc int
	var startAt, endAt sql.NullTime
	err = tx.QueryRow(`
		SELECT nGoodsNo, sItemInx, nQuantity, nPriceXelionCoins, nPriceSlimeCoins,
		       nStock, nMaxPerAccount, dStartAt, dEndAt
		FROM tShopItem
		WHERE nShopItemID = ? AND bActive = 1
		FOR UPDATE
	`, req.ShopItemID).Scan(&goodsNo, &itemInx, &quantity, &priceXC, &priceSC, &stock, &maxPerAcc, &startAt, &endAt)
	if err != nil {
		if err == sql.ErrNoRows {
			return nil, ErrStoreItemNotFound
		}
		return nil, err
	}

	now := time.Now()
	if (startAt.Valid && now.Before(startAt.Time)) || (endAt.Valid && now.After(endAt.Time)) {
		return nil, ErrStoreItemNotFound
	}
	if stock == 0 {
		return nil, ErrStoreOutOfStock
	}

	price := priceXC
	if currency == "SlimeCoins" {
		price = priceSC
	}
	if price <= 0 {
		return nil, ErrStoreInvalidCurrency
	}

	// 2. Validar límite por cuenta
	if maxPerAcc > 0 {
		var bought int
		if err := tx.QueryRow(
			"SELECT COUNT(*) FROM tItemShopLog WHERE nUserNo = ? AND nShopItemID = ?",
			req.UserNo, req.ShopItemID,
		).Scan(&bought); err != nil {
			return nil, err
		}
		if bought >= maxPerAcc {
			return nil, ErrStoreAccountLimit
		}
	}

	// 3. Resolver destinatario (cuenta propia o regalo a personaje)
	targetUserNo := req.UserNo
	targetCharName := strings.TrimSpace(req.TargetCharName)
	if mode == "gift" && targetCharName != "" {
		err := tx.QueryRow(
			"SELECT nUserNo FROM tCharacter WHERE sID = ? AND bDeleted = 0 LIMIT 1",
			targetCharName,
		).Scan(&targetUserNo)
		if err != nil {
			if err == sql.ErrNoRows {
				return nil, ErrStoreGiftTargetNotFnd
			}
			return nil, err
		}
	} else {
		mode = "buy"
		targetCharName = ""
	}

	// 4. Bloquear y validar saldo en tUser
	var curXC, curSC int
	if err := tx.QueryRow(
		"SELECT COALESCE(sXelionCoins, 0), COALESCE(sSlimeCoins, 0) FROM tUser WHERE nUserNo = ? FOR UPDATE",
		req.UserNo,
	).Scan(&curXC, &curSC); err != nil {
		return nil, err
	}

	balBefore := curXC
	newXC, newSC := curXC, curSC
	if currency == "XelionCoins" {
		if curXC < price {
			return nil, ErrStoreInsufficientCoin
		}
		newXC = curXC - price
		if _, err := tx.Exec("UPDATE tUser SET sXelionCoins = ? WHERE nUserNo = ?", newXC, req.UserNo); err != nil {
			return nil, err
		}
	} else {
		balBefore = curSC
		if curSC < price {
			return nil, ErrStoreInsufficientCoin
		}
		newSC = curSC - price
		if _, err := tx.Exec("UPDATE tUser SET sSlimeCoins = ? WHERE nUserNo = ?", newSC, req.UserNo); err != nil {
			return nil, err
		}
	}
	balAfter := balBefore - price

	// 5. Descontar stock si es limitado
	newStock := stock
	if stock > 0 {
		newStock = stock - 1
		if _, err := tx.Exec("UPDATE tShopItem SET nStock = nStock - 1 WHERE nShopItemID = ?", req.ShopItemID); err != nil {
			return nil, err
		}
	}

	// 6. Acreditar nGoodsNo en tChargeItem (Inventario Premium)
	orderNo := time.Now().UnixMicro()
	if _, err := tx.Exec(
		"INSERT INTO tChargeItem (userNo, orderNo, goodsNo, amount, registerDate, isDraw) VALUES (?, ?, ?, 1, NOW(), 0)",
		targetUserNo, orderNo, goodsNo,
	); err != nil {
		return nil, fmt.Errorf("insert tChargeItem failed: %w", err)
	}

	// 7. Registrar auditoría en tItemShopLog
	var targetUserArg interface{}
	if mode == "gift" {
		targetUserArg = targetUserNo
	}
	if _, err := tx.Exec(`
		INSERT INTO tItemShopLog
		  (nUserNo, nCharNo, nShopItemID, nGoodsNo, sItemInx, nQuantity, sCurrency,
		   nPricePaid, nBalanceBefore, nBalanceAfter, sMode, nTargetUserNo, sTargetCharName, sIP)
		VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?)
	`, req.UserNo, req.CharNo, req.ShopItemID, goodsNo, itemInx, quantity, currency,
		price, balBefore, balAfter, mode, targetUserArg, targetCharName, req.IP); err != nil {
		return nil, fmt.Errorf("insert tItemShopLog failed: %w", err)
	}

	if err := tx.Commit(); err != nil {
		return nil, fmt.Errorf("commit shop tx failed: %w", err)
	}

	msg := "Compra completada. Revisa tu Inventario Premium."
	if mode == "gift" {
		msg = fmt.Sprintf("Regalo enviado a %s.", targetCharName)
	}

	return &StorePurchaseResult{
		OK:          true,
		Message:     msg,
		ShopItemID:  req.ShopItemID,
		GoodsNo:     goodsNo,
		XelionCoins: newXC,
		SlimeCoins:  newSC,
		Stock:       newStock,
	}, nil
}
