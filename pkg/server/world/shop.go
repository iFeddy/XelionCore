package world

import (
	"encoding/json"
	"errors"
	"fmt"
	"log"
	"strings"

	"github.com/iFeddy/XelionCore/pkg/database"
	"github.com/iFeddy/XelionCore/pkg/network"
	"github.com/iFeddy/XelionCore/pkg/protocol"
)

type shopCatalogPayload struct {
	XelionCoins int                      `json:"xelionCoins"`
	SlimeCoins  int                      `json:"slimeCoins"`
	Categories  []database.StoreCategory `json:"categories"`
	Items       []database.StoreItem     `json:"items"`
}

type shopBuyRequestPayload struct {
	ShopItemID     int    `json:"shopItemId"`
	Currency       string `json:"currency"`
	Mode           string `json:"mode"`
	TargetCharName string `json:"targetCharName"`
}

func (h *Handler) getStoreRepo() database.StoreRepository {
	if h.accountRepo == nil {
		return nil
	}
	sr, _ := h.accountRepo.(database.StoreRepository)
	return sr
}

// handleXelionShopCatalogReq responde 0x1384 con el catálogo activo de MySQL y los saldos del jugador (0x1385).
func (h *Handler) handleXelionShopCatalogReq(client *network.Client, _ *protocol.Packet) {
	payload := shopCatalogPayload{
		Categories: []database.StoreCategory{},
		Items:      []database.StoreItem{},
	}

	if sr := h.getStoreRepo(); sr != nil {
		if client.AccountID > 0 {
			if bal, err := sr.GetStoreBalances(client.AccountID); err == nil {
				payload.XelionCoins = bal.XelionCoins
				payload.SlimeCoins = bal.SlimeCoins
			} else {
				log.Printf("[World][Shop] GetStoreBalances(user=%d) error: %v", client.AccountID, err)
			}
		}
		if cats, items, err := sr.GetStoreCatalog(); err == nil {
			payload.Categories = cats
			payload.Items = items
		} else {
			log.Printf("[World][Shop] GetStoreCatalog error: %v", err)
		}
	}

	raw, err := json.Marshal(payload)
	if err != nil {
		log.Printf("[World][Shop] Marshal catalog failed: %v", err)
		return
	}

	// Enviar en chunks <= 12 KB para respetar el límite de 16 KB de PgNet en Fiesta.exe.
	// Cabecera por chunk: uint16 chunkIdx + uint16 totalChunks + payload UTF-8.
	const maxChunkBytes = 12288
	totalChunks := (len(raw) + maxChunkBytes - 1) / maxChunkBytes
	if totalChunks == 0 {
		totalChunks = 1
	}
	for i := 0; i < totalChunks; i++ {
		start := i * maxChunkBytes
		end := start + maxChunkBytes
		if end > len(raw) {
			end = len(raw)
		}
		w := protocol.NewPacketWriter(protocol.PROTO_NC_XELION_SHOP_CATALOG_ACK)
		w.WriteUint16(uint16(i))
		w.WriteUint16(uint16(totalChunks))
		w.WriteBytes(raw[start:end])
		_ = client.SendPacket(w)
	}
}

// handleXelionShopBuyReq procesa una compra/regalo (0x1386) en una transacción atómica MySQL y responde 0x1387.
func (h *Handler) handleXelionShopBuyReq(client *network.Client, pkt *protocol.Packet) {
	sendAck := func(res database.StorePurchaseResult) {
		raw, err := json.Marshal(res)
		if err != nil {
			return
		}
		w := protocol.NewPacketWriter(protocol.PROTO_NC_XELION_SHOP_BUY_ACK)
		w.WriteBytes(raw)
		_ = client.SendPacket(w)
	}

	sr := h.getStoreRepo()
	if sr == nil || client.AccountID <= 0 {
		sendAck(database.StorePurchaseResult{OK: false, Message: "Tienda no disponible en este momento."})
		return
	}

	rawReq, err := pkt.Reader.ReadBytes(pkt.Reader.Remaining())
	if err != nil {
		sendAck(database.StorePurchaseResult{OK: false, Message: "Solicitud de compra inválida."})
		return
	}
	var req shopBuyRequestPayload
	if err := json.Unmarshal(rawReq, &req); err != nil {
		sendAck(database.StorePurchaseResult{OK: false, Message: "Solicitud de compra inválida."})
		return
	}

	res, err := sr.PurchaseStoreItem(database.StorePurchaseRequest{
		UserNo:         client.AccountID,
		CharNo:         client.CharacterID,
		ShopItemID:     req.ShopItemID,
		Currency:       req.Currency,
		Mode:           req.Mode,
		TargetCharName: req.TargetCharName,
		IP:             client.RemoteAddr(),
	})
	if err != nil {
		bal, _ := sr.GetStoreBalances(client.AccountID)
		log.Printf("[World][Shop] Purchase failed (user=%d char=%d item=%d): %v",
			client.AccountID, client.CharacterID, req.ShopItemID, err)
		msg := "No se pudo completar la operación. Intentá nuevamente."
		highlight := ""
		switch {
		case errors.Is(err, database.ErrStoreGiftTargetNotFnd):
			target := strings.TrimSpace(req.TargetCharName)
			msg = fmt.Sprintf("No encontramos al personaje %s. Revisá el nombre e intentá nuevamente.", target)
			highlight = target
		case errors.Is(err, database.ErrStoreInsufficientCoin):
			msg = "No tenés saldo suficiente para completar esta operación."
		case errors.Is(err, database.ErrStoreOutOfStock):
			msg = "Este artículo se encuentra agotado."
		case errors.Is(err, database.ErrStoreAccountLimit):
			msg = "Ya alcanzaste el límite de compras por cuenta para este artículo."
		case errors.Is(err, database.ErrStoreInvalidCurrency):
			msg = "Esta moneda no está habilitada para este artículo."
		case errors.Is(err, database.ErrStoreItemNotFound):
			msg = "El artículo no existe o ya no está disponible."
		}
		sendAck(database.StorePurchaseResult{
			OK:          false,
			Message:     msg,
			Highlight:   highlight,
			ShopItemID:  req.ShopItemID,
			XelionCoins: bal.XelionCoins,
			SlimeCoins:  bal.SlimeCoins,
		})
		return
	}

	log.Printf("[World][Shop] Purchase OK: user=%d char=%d shopItem=%d goodsNo=%d currency=%s mode=%s -> XC=%d SC=%d",
		client.AccountID, client.CharacterID, res.ShopItemID, res.GoodsNo, req.Currency, req.Mode, res.XelionCoins, res.SlimeCoins)
	sendAck(*res)
}

type shopCharLookupRequestPayload struct {
	CharName string `json:"charName"`
}

// handleXelionShopCharLookupReq consulta tCharacter + tCharacterShape para doble verificación antes de regalar (0x1388 -> 0x1389).
func (h *Handler) handleXelionShopCharLookupReq(client *network.Client, pkt *protocol.Packet) {
	sendAck := func(res database.StoreGiftRecipient) {
		raw, err := json.Marshal(res)
		if err != nil {
			return
		}
		w := protocol.NewPacketWriter(protocol.PROTO_NC_XELION_SHOP_CHAR_LOOKUP_ACK)
		w.WriteBytes(raw)
		_ = client.SendPacket(w)
	}

	sr := h.getStoreRepo()
	if sr == nil {
		sendAck(database.StoreGiftRecipient{Found: false, Message: "Tienda no disponible en este momento."})
		return
	}

	rawReq, err := pkt.Reader.ReadBytes(pkt.Reader.Remaining())
	if err != nil {
		sendAck(database.StoreGiftRecipient{Found: false, Message: "Solicitud inválida."})
		return
	}
	var req shopCharLookupRequestPayload
	if err := json.Unmarshal(rawReq, &req); err != nil {
		sendAck(database.StoreGiftRecipient{Found: false, Message: "Solicitud inválida."})
		return
	}

	res, err := sr.LookupGiftRecipient(req.CharName)
	if err != nil {
		log.Printf("[World][Shop] LookupGiftRecipient(%q) error: %v", req.CharName, err)
		sendAck(database.StoreGiftRecipient{Found: false, Message: "No se pudo verificar el personaje. Intentá nuevamente."})
		return
	}
	sendAck(*res)
}

type shopHistoryPayload struct {
	Entries []database.StoreHistoryEntry `json:"entries"`
}

// handleXelionShopHistoryReq devuelve el historial reciente de tItemShopLog para la cuenta (0x138A -> 0x138B).
func (h *Handler) handleXelionShopHistoryReq(client *network.Client, _ *protocol.Packet) {
	payload := shopHistoryPayload{Entries: []database.StoreHistoryEntry{}}
	if sr := h.getStoreRepo(); sr != nil && client.AccountID > 0 {
		if entries, err := sr.GetStoreHistory(client.AccountID, 50); err == nil {
			payload.Entries = entries
		} else {
			log.Printf("[World][Shop] GetStoreHistory(user=%d) error: %v", client.AccountID, err)
		}
	}

	raw, err := json.Marshal(payload)
	if err != nil {
		return
	}
	w := protocol.NewPacketWriter(protocol.PROTO_NC_XELION_SHOP_HISTORY_ACK)
	w.WriteBytes(raw)
	_ = client.SendPacket(w)
}

type shopLimitedPayload struct {
	Items []database.StoreLimitedItem `json:"items"`
}

// handleXelionShopLimitedReq devuelve los objetos con tiempo limitado del personaje (0x138C -> 0x138D).
func (h *Handler) handleXelionShopLimitedReq(client *network.Client, _ *protocol.Packet) {
	payload := shopLimitedPayload{Items: []database.StoreLimitedItem{}}
	if sr := h.getStoreRepo(); sr != nil && client.CharacterID > 0 {
		if items, err := sr.GetLimitedItems(client.CharacterID); err == nil {
			payload.Items = items
		} else {
			log.Printf("[World][Shop] GetLimitedItems(char=%d) error: %v", client.CharacterID, err)
		}
	}

	raw, err := json.Marshal(payload)
	if err != nil {
		return
	}
	w := protocol.NewPacketWriter(protocol.PROTO_NC_XELION_SHOP_LIMITED_ACK)
	w.WriteBytes(raw)
	_ = client.SendPacket(w)
}
