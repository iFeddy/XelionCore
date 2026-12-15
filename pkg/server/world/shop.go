package world

import (
	"encoding/json"
	"log"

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
		sendAck(database.StorePurchaseResult{
			OK:          false,
			Message:     err.Error(),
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
