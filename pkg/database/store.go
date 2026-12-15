package database

import (
	"database/sql"
	"errors"
	"fmt"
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
	OK          bool   `json:"ok"`
	Message     string `json:"message"`
	ShopItemID  int    `json:"shopItemId"`
	GoodsNo     uint32 `json:"goodsNo"`
	XelionCoins int    `json:"xelionCoins"`
	SlimeCoins  int    `json:"slimeCoins"`
	Stock       int    `json:"stock"`
}

// StoreRepository expone el acceso al Item Mall en MySQL (tShopCategory, tShopItem, tItemShopLog, tUser, tChargeItem).
type StoreRepository interface {
	GetStoreBalances(userNo int) (StoreBalances, error)
	GetStoreCatalog() ([]StoreCategory, []StoreItem, error)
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
		SELECT nShopItemID, nCategoryID, nGoodsNo, sItemInx, nQuantity, sTags,
		       nPriceXelionCoins, nOriginalPriceXelionCoins,
		       nPriceSlimeCoins, nOriginalPriceSlimeCoins,
		       nDiscountPct, bIsNew, sImagePath, nStock, nMaxPerAccount, nSortOrder
		FROM tShopItem
		WHERE bActive = 1
		  AND (dStartAt IS NULL OR dStartAt <= NOW())
		  AND (dEndAt IS NULL OR dEndAt >= NOW())
		ORDER BY nSortOrder ASC, nShopItemID ASC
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
