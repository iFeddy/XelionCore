package zone

import (
	"fmt"
	"log"
	"math/rand"
	"sort"
	"strings"
	"sync"
	"time"

	"github.com/iFeddy/XelionCore/pkg/data/blockinfo"
	"github.com/iFeddy/XelionCore/pkg/data/classparam"
	"github.com/iFeddy/XelionCore/pkg/data/combat"
	"github.com/iFeddy/XelionCore/pkg/data/field"
	"github.com/iFeddy/XelionCore/pkg/data/item"
	"github.com/iFeddy/XelionCore/pkg/data/npc"
	"github.com/iFeddy/XelionCore/pkg/data/shn"
	"github.com/iFeddy/XelionCore/pkg/database"
	"github.com/iFeddy/XelionCore/pkg/network"
	"github.com/iFeddy/XelionCore/pkg/protocol"
)

// Handler processes incoming packets for the Zone Server.
type Handler struct {
	worldID           byte
	zoneNo            uint16
	multiNode         bool
	mu                sync.RWMutex
	charRepo          database.CharacterRepository
	accountRepo       *database.MySQLAccountRepository
	accountShopRepo   database.AccountShopRepository
	transfers         *database.TransferManager
	dataStore         *DataStore
	classStore        *classparam.Store
	fieldStore        *field.Store
	npcStore          *npc.Store
	mobInfoSHN        *shn.File
	chkEngine         *shn.ChecksumEngine
	itemStore         *item.Store
	players           map[*network.Client]*ZonePlayer
	mapManager        *MapManager
	gameLogDispatcher *database.GameLogDispatcher
	s2s               *S2SCoordinator
	kqRuntime         *ZoneKQRuntime
	repurchaseMu       sync.RWMutex
	repurchaseCache    map[int][]*RepurchaseEntry
	guildStorageMu     sync.Mutex // serializa retiros concurrentes de GuildStorage / AcademyStorage
	petResummonMu      sync.Mutex
	pendingPetResummon map[uint32]*PetLinkResummonState
	lastQuestResetDay  string
}

// SetGameLogDispatcher configura el despachador de logs de auditoría para ZoneService.
func (h *Handler) SetGameLogDispatcher(disp *database.GameLogDispatcher) {
	h.mu.Lock()
	defer h.mu.Unlock()
	h.gameLogDispatcher = disp
}

// GameLogDispatcher retorna el despachador de logs configurado.
func (h *Handler) GameLogDispatcher() *database.GameLogDispatcher {
	h.mu.RLock()
	defer h.mu.RUnlock()
	return h.gameLogDispatcher
}

// SetMultiNode habilita o deshabilita el filtrado y enrutamiento multi-nodo Zone00..Zone04.
func (h *Handler) SetMultiNode(enabled bool) {
	h.mu.Lock()
	defer h.mu.Unlock()
	h.multiNode = enabled
}

// IsMultiNode indica si el Handler opera en topología multi-nodo Zone00..Zone04.
func (h *Handler) IsMultiNode() bool {
	h.mu.RLock()
	defer h.mu.RUnlock()
	return h.multiNode
}

// S2S retorna el coordinador S2S (138 wms_NC_* / 196 gds_NC_*) del Handler.
func (h *Handler) S2S() *S2SCoordinator {
	h.mu.RLock()
	defer h.mu.RUnlock()
	return h.s2s
}

// MapManager retorna el administrador de mapas de Zone.
func (h *Handler) MapManager() *MapManager {
	h.mu.RLock()
	defer h.mu.RUnlock()
	return h.mapManager
}

// NewHandler initializes a new Zone packet handler.
func NewHandler(charRepo database.CharacterRepository, transfers *database.TransferManager, classStore *classparam.Store, fieldStore *field.Store, chkEngine *shn.ChecksumEngine) *Handler {
	h := &Handler{
		charRepo:   charRepo,
		transfers:  transfers,
		classStore: classStore,
		fieldStore: fieldStore,
		chkEngine:  chkEngine,
		players:    make(map[*network.Client]*ZonePlayer),
		mapManager: NewMapManager(fieldStore),
		s2s:        NewS2SCoordinator(),
		kqRuntime:  newZoneKQRuntime(),
	}
	h.mapManager.SetHandler(h)
	return h
}

// HandlePacket routes packets to their specific handlers using official PROTO_NC_* opcodes.
func (h *Handler) HandlePacket(client *network.Client, pkt *protocol.Packet) {
	switch pkt.OpCode {
	case protocol.PROTO_NC_MAP_LOGIN_REQ:
		h.handleTransferKey(client, pkt)
	case protocol.PROTO_NC_MAP_LOGINCOMPLETE_CMD, protocol.PROTO_NC_KQ_LIST_REFRESH_REQ:
		h.handleClientReady(client, pkt)
	case protocol.PROTO_NC_MISC_SEED_REQ:
		h.handleSeedReq(client, pkt)
	case protocol.PROTO_NC_MISC_HIDE_EXCEPT_ME_ON_CMD:
		h.handleHideExceptMeOn(client, pkt)
	case protocol.PROTO_NC_MISC_HIDE_EXCEPT_ME_OFF_CMD:
		h.handleHideExceptMeOff(client, pkt)
	case protocol.PROTO_NC_BRIEFINFO_INFORM_CMD:
		h.handleBriefInfoInform(client, pkt)
	case protocol.PROTO_NC_ACT_WALK_REQ:
		h.handleWalk(client, pkt)
	case protocol.PROTO_NC_ACT_RUN_REQ:
		h.handleRun(client, pkt)
	case protocol.PROTO_NC_ACT_MOVEWALK_CMD:
		h.handleMoveWalk(client, pkt)
	case protocol.PROTO_NC_ACT_MOVERUN_CMD:
		h.handleMoveRun(client, pkt)
	case protocol.PROTO_NC_ACT_STOP_REQ:
		h.handleStop(client, pkt)
	case protocol.PROTO_NC_ACT_JUMP_CMD:
		h.handleJump(client, pkt)
	case protocol.PROTO_NC_ACT_EMOTICON_CMD:
		h.handleEmoticon(client, pkt)
	case protocol.PROTO_NC_ACT_EMOTICONSTOP_CMD:
		h.handleEmoticonStop(client, pkt)
	case protocol.PROTO_NC_ACT_CHAT_REQ:
		h.handleChatNormal(client, pkt)
	case protocol.PROTO_NC_ACT_PITCHTENT_REQ:
		h.handleBeginRest(client, pkt)
	case protocol.PROTO_NC_ACT_FOLDTENT_REQ:
		h.handleEndRest(client, pkt)
	case protocol.PROTO_NC_ACT_GATHERSTART_REQ:
		h.handleGatherStart(client, pkt)
	case protocol.PROTO_NC_ACT_GATHERCANCEL_CMD:
		h.handleGatherCancel(client, pkt)
	case protocol.PROTO_NC_ACT_GATHERCOMPLETE_REQ:
		h.handleGatherComplete(client, pkt)
	case protocol.PROTO_NC_ACT_RIDE_FEEDING_REQ:
		h.handleRideFeeding(client, pkt)
	case protocol.PROTO_NC_MOVER_RIDE_ON_REQ:
		h.handleMoverRideOn(client, pkt)
	case protocol.PROTO_NC_MOVER_RIDE_OFF_REQ:
		h.handleMoverRideOff(client, pkt)
	case protocol.PROTO_NC_MAP_WING_SAVE_REQ:
		h.handleWingSave(client, pkt)
	case protocol.PROTO_NC_MAP_TONORMALCOORD_CMD:
		h.handleToNormalCoord(client, pkt)
	case protocol.PROTO_NC_ACT_ENDOFTRADE_CMD:
		h.handleEndOfTradeCmd(client, pkt)
	case protocol.PROTO_NC_ACT_PRODUCE_CAST_REQ:
		h.handleActProduceCastReq(client, pkt)
	case protocol.PROTO_NC_ACT_PRODUCE_CASTABORT_CMD:
		h.handleActProduceCastAbortCmd(client, pkt)
	case protocol.PROTO_NC_ACT_ACTIONBYITEM_REQ:
		h.handleActionByItemReq(client, pkt)
	case protocol.PROTO_NC_ACT_NPCCLICK_CMD:
		h.handleActNPCClickCmd(client, pkt)
	case protocol.PROTO_NC_ACT_NPCMENUOPEN_ACK:
		h.handleActNPCMenuOpenAck(client, pkt)
	case protocol.PROTO_NC_ACT_NPC_MENU_CMD:
		h.handleActNPCMenuCmd(client, pkt)
	case protocol.PROTO_NC_ACT_AUTO_WAY_FINDING_USE_GATE_REQ:
		h.handleUseGate(client, pkt)
	case protocol.PROTO_NC_MAP_MULTY_LINK_SELECT_REQ:
		h.handleMultyLinkSelect(client, pkt)
	case protocol.PROTO_NC_MAP_TOWNPORTAL_REQ:
		h.handleTownPortal(client, pkt)
	case protocol.PROTO_NC_MAP_WING_FLY_REQ:
		h.handleWingFly(client, pkt)
	case protocol.PROTO_NC_ITEM_BUY_REQ:
		h.handleItemBuyReq(client, pkt)
	case protocol.PROTO_NC_ITEM_SELL_REQ:
		h.handleItemSellReq(client, pkt)
	case protocol.PROTO_NC_ITEM_REPURCHASE_REQ:
		h.handleItemRepurchaseReq(client, pkt)
	case protocol.PROTO_NC_ITEM_UPGRADE_REQ:
		h.handleItemUpgradeReq(client, pkt)
	case protocol.PROTO_NC_ITEM_NEW_UPGRADE_REQ:
		h.handleItemNewUpgradeReq(client, pkt)
	case protocol.PROTO_NC_ITEM_BRACELET_UPGRADE_REQ:
		h.handleItemBraceletUpgradeReq(client, pkt)
	case protocol.PROTO_NC_ITEM_MOVER_UPGRADE_REQ:
		h.handleItemMoverUpgradeReq(client, pkt)
	case protocol.PROTO_NC_ITEM_USEABORT_CMD:
		h.handleItemUseAbortCmd(client, pkt)
	case protocol.PROTO_NC_ITEM_DEPOSIT_REQ:
		h.handleItemDepositReq(client, pkt)
	case protocol.PROTO_NC_ITEM_WITHDRAW_REQ:
		h.handleItemWithdrawReq(client, pkt)
	case protocol.PROTO_NC_ITEM_GUILD_STORAGE_WITHDRAW_REQ:
		h.handleItemGuildStorageWithdrawReq(client, pkt)
	case protocol.PROTO_NC_ITEM_OPENSTORAGEPAGE_REQ:
		h.handleItemOpenStoragePageReq(client, pkt)
	case protocol.PROTO_NC_ITEM_ACCOUNT_STORAGE_OPEN_CMD:
		h.handleAccountStorageOpenCmd(client, pkt)
	case protocol.PROTO_NC_ITEM_ACCOUNT_STORAGE_CLOSE_CMD:
		h.handleAccountStorageCloseCmd(client, pkt)
	case protocol.PROTO_NC_ITEM_GUILD_ACADEMY_REWARD_STORAGE_WITHDRAW_REQ:
		h.handleItemAcademyStorageWithdrawReq(client, pkt)
	case protocol.PROTO_NC_ITEM_GUILD_ACADEMY_REWARD_STORAGE_DEPOSIT_REQ:
		h.handleItemAcademyStorageDepositReq(client, pkt)
	case protocol.PROTO_NC_GUILD_ACADEMY_REWARD_STORAGE_OPEN_REQ:
		h.handleGuildAcademyRewardStorageOpenReq(client, pkt)
	case protocol.PROTO_NC_GUILD_ACADEMY_REWARD_STORAGE_CLOSE_CMD:
		h.handleGuildAcademyRewardStorageCloseCmd(client, pkt)
	case protocol.PROTO_NC_ITEM_DISMANTLE_REQ:
		h.handleItemDismantleReq(client, pkt)
	case protocol.PROTO_NC_ITEM_MIX_ITEM_REQ:
		h.handleItemMixItemReq(client, pkt)
	case protocol.PROTO_NC_ITEM_MH_FURNITURE_ENDURE_KIT_USE_REQ:
		h.handleMHFurnitureEndureKitUseReq(client, pkt)
	case protocol.PROTO_NC_ITEM_WEAPONENDURE_CHARGE_REQ:
		h.handleWeaponEndureChargeReq(client, pkt)
	case protocol.PROTO_NC_ITEM_SHIELDENDURE_CHARGE_REQ:
		h.handleShieldEndureChargeReq(client, pkt)
	case protocol.PROTO_NC_ITEM_DICE_GAME_START_REQ:
		h.handleDiceGameStartReq(client, pkt)
	case protocol.PROTO_NC_ITEM_ENCHANT_ADD_GEM_REQ:
		h.handleItemEnchantAddGemReq(client, pkt)
	case protocol.PROTO_NC_ITEM_ENCHANT_REMOVE_GEM_REQ:
		h.handleItemEnchantRemoveGemReq(client, pkt)
	case protocol.PROTO_NC_ITEM_ENCHANT_ADD_NEW_SOCKET_REQ:
		h.handleItemEnchantAddNewSocketReq(client, pkt)
	case protocol.PROTO_NC_ITEM_EQUIP_BELONGED_CANCEL_USE_REQ:
		h.handleEquipBelongedCancelUseReq(client, pkt)
	case protocol.PROTO_NC_ITEM_MINIMON_EQUIP_REQ:
		h.handleMinimonEquipReq(client, pkt)
	case protocol.PROTO_NC_ITEM_RANDOMOPTION_CHANGE_REQ:
		h.handleRandomOptionChangeReq(client, pkt)
	case protocol.PROTO_NC_ITEM_RANDOMOPTION_CHANGE_ACCEPT_REQ:
		h.handleRandomOptionChangeAcceptReq(client, pkt)
	case protocol.PROTO_NC_ITEM_RANDOMOPTION_RECOVER_COUNT_LIMIT_REQ:
		h.handleRandomOptionRecoverCountLimitReq(client, pkt)
	case protocol.PROTO_NC_ITEM_CHAT_COLOR_CHANGE_REQ:
		h.handleChatColorChangeReq(client, pkt)
	case protocol.PROTO_NC_ITEM_TERMEXTEND_REQ:
		h.handleTermExtendReq(client, pkt)
	case protocol.PROTO_NC_ITEM_CLASS_CHANGE_REQ:
		h.handleClassChangeReq(client, pkt)
	case protocol.PROTO_NC_ITEM_MAPLINK_SCROLL_REQ:
		h.handleMapLinkScrollReq(client, pkt)
	case protocol.PROTO_NC_ITEM_REWARDINVENOPEN_REQ:
		h.handleRewardInvenOpen(client, pkt)
	case protocol.PROTO_NC_ITEM_CHARGEDINVENOPEN_REQ:
		h.handleChargedInvenOpen(client, pkt)
	case protocol.PROTO_NC_ITEM_CHARGED_WITHDRAW_REQ:
		h.handleChargedWithdraw(client, pkt)
	case protocol.PROTO_NC_ITEM_RELOC_REQ:
		h.handleItemReloc(client, pkt)
	case protocol.PROTO_NC_ITEM_SPLIT_REQ:
		h.handleItemSplit(client, pkt)
	case protocol.PROTO_NC_ITEM_EQUIP_REQ:
		h.handleItemEquip(client, pkt)
	case protocol.PROTO_NC_ITEM_RINGEQUIP_REQ:
		h.handleItemRingEquip(client, pkt)
	case protocol.PROTO_NC_ITEM_UNEQUIP_REQ:
		h.handleItemUnequip(client, pkt)
	case protocol.PROTO_NC_ITEM_USE_REQ:
		h.handleItemUse(client, pkt)
	case protocol.PROTO_NC_ITEM_DROP_REQ:
		h.handleItemDrop(client, pkt)
	case protocol.PROTO_NC_ITEM_PICK_REQ:
		h.handleItemPick(client, pkt)
	case protocol.PROTO_NC_ITEM_AUTO_ARRANGE_INVEN_REQ:
		h.handleAutoArrangeInven(client, pkt)
	case protocol.PROTO_NC_MAIL_OPEN_REQ:
		h.handleMailOpenReq(client, pkt)
	case protocol.PROTO_NC_MAIL_LIST_REQ:
		h.handleMailListReq(client, pkt)
	case protocol.PROTO_NC_MAIL_TAB_REQ:
		h.handleMailTabReq(client, pkt)
	case protocol.PROTO_NC_MAIL_READ_REQ:
		h.handleMailReadReq(client, pkt)
	case protocol.PROTO_NC_MAIL_SEND_REQ:
		h.handleMailSendReq(client, pkt)
	case protocol.PROTO_NC_MAIL_ATTACH_REQ:
		h.handleMailAttachReq(client, pkt)
	case protocol.PROTO_NC_MAIL_CLAIM_REQ:
		h.handleMailClaimReq(client, pkt)
	case protocol.PROTO_NC_MAIL_DELETE_REQ:
		h.handleMailDeleteReq(client, pkt)
	case protocol.PROTO_NC_TRADE_PROPOSE_REQ:
		h.handleTradeProposeReq(client, pkt)
	case protocol.PROTO_NC_TRADE_PROPOSE_ASKNO_ACK:
		h.handleTradeProposeAskNoAck(client, pkt)
	case protocol.PROTO_NC_TRADE_PROPOSEYES_ACK:
		h.handleTradeProposeYesAck(client, pkt)
	case protocol.PROTO_NC_TRADE_PROPOSE_CANCEL_CMD:
		h.handleTradeProposeCancelCmd(client, pkt)
	case protocol.PROTO_NC_TRADE_CANCEL_REQ:
		h.handleTradeCancelReq(client, pkt)
	case protocol.PROTO_NC_TRADE_UPBOARD_REQ:
		h.handleTradeUpboardReq(client, pkt)
	case protocol.PROTO_NC_TRADE_DOWNBOARD_REQ:
		h.handleTradeDownboardReq(client, pkt)
	case protocol.PROTO_NC_TRADE_CENBOARDING_REQ:
		h.handleTradeCenBoardingReq(client, pkt)
	case protocol.PROTO_NC_TRADE_BOARDLOCK_REQ:
		h.handleTradeBoardLockReq(client, pkt)
	case protocol.PROTO_NC_TRADE_DECIDE_REQ:
		h.handleTradeDecideReq(client, pkt)
	case protocol.PROTO_NC_BOOTH_OPEN_REQ:
		h.handleBoothOpenReq(client, pkt)
	case protocol.PROTO_NC_BOOTH_CLOSE_REQ:
		h.handleBoothCloseReq(client, pkt)
	case protocol.PROTO_NC_BOOTH_ENTRY_REQ:
		h.handleBoothEntryReq(client, pkt)
	case protocol.PROTO_NC_BOOTH_REFRESH_REQ:
		h.handleBoothRefreshReq(client, pkt)
	case protocol.PROTO_NC_BOOTH_ITEMTRADE_REQ:
		h.handleBoothItemTradeReq(client, pkt)
	case protocol.PROTO_NC_BOOTH_INTERIORSTART_REQ:
		h.handleBoothInteriorStartReq(client, pkt)
	case protocol.PROTO_NC_BOOTH_SEARCH_ITEM_LIST_CATEGORIZED_REQ:
		h.handleBoothSearchItemListCategorizedReq(client, pkt)
	case protocol.PROTO_NC_BOOTH_SEARCH_BOOTH_POSITION_REQ:
		h.handleBoothSearchBoothPositionReq(client, pkt)
	case protocol.PROTO_NC_SOULSTONE_HP_BUY_REQ:
		h.handleSoulStoneHPBuy(client, pkt)
	case protocol.PROTO_NC_SOULSTONE_SP_BUY_REQ:
		h.handleSoulStoneSPBuy(client, pkt)
	case protocol.PROTO_NC_SOULSTONE_HP_USE_REQ:
		h.handleSoulStoneHPUse(client, pkt)
	case protocol.PROTO_NC_SOULSTONE_SP_USE_REQ:
		h.handleSoulStoneSPUse(client, pkt)
	case protocol.PROTO_NC_BAT_TARGETTING_REQ:
		h.handleTargettingReq(client, pkt)
	case protocol.PROTO_NC_BAT_UNTARGET_REQ:
		h.handleUntargetReq(client, pkt)
	case protocol.PROTO_NC_BAT_BASHSTART_CMD:
		h.handleBashStartCmd(client, pkt)
	case protocol.PROTO_NC_BAT_BASHSTOP_CMD:
		h.handleBashStopCmd(client, pkt)
	case protocol.PROTO_NC_BAT_ASSIST_REQ:
		h.handleAssistReq(client, pkt)
	case protocol.PROTO_NC_BAT_SKILLBASH_OBJ_CAST_REQ:
		h.handleSkillBashObjCastReq(client, pkt)
	case protocol.PROTO_NC_BAT_SKILLBASH_FLD_CAST_REQ:
		h.handleSkillBashFldCastReq(client, pkt)
	case protocol.PROTO_NC_BAT_SKILLBASH_CASTABORT_REQ:
		h.handleSkillBashCastAbortReq(client, pkt)
	case protocol.PROTO_NC_BAT_ABSTATE_ERASE_REQ:
		h.handleAbStateEraseReq(client, pkt)
	case protocol.PROTO_NC_MOVER_SKILLBASH_OBJ_CAST_REQ:
		h.handleMoverSkillBashObjCastReq(client, pkt)
	case protocol.PROTO_NC_MOVER_SKILLBASH_FLD_CAST_REQ:
		h.handleMoverSkillBashFldCastReq(client, pkt)
	case protocol.PROTO_NC_SKILL_EMPOWALLOC_REQ:
		h.handleSkillEmpowAllocReq(client, pkt)
	case protocol.PROTO_NC_SKILL_PRODUCTFIELD_REQ:
		h.handleSkillProductFieldReq(client, pkt)
	case protocol.PROTO_NC_SKILL_UNLEARN_REQ:
		h.handleSkillUnlearnReq(client, pkt)
	case protocol.PROTO_NC_SKILL_REPLYREVIVE_CMD:
		h.handleSkillReplyReviveCmd(client, pkt)
	case protocol.PROTO_NC_ITEM_USE_ACTIVESKILL_REQ:
		h.handleItemUseActiveSkillReq(client, pkt)
	case protocol.PROTO_NC_CHAR_STAT_INCPOINT_REQ:
		h.handleCharStatIncPointReq(client, pkt)
	case protocol.PROTO_NC_CHAR_STAT_DECPOINT_REQ:
		h.handleCharStatDecPointReq(client, pkt)
	case protocol.PROTO_NC_CHAR_REVIVE_REQ:
		h.handleCharReviveReq(client, pkt)
	case protocol.PROTO_NC_CHAR_REBIRTH_CMD:
		h.handleCharRebirthCmd(client, pkt)
	case protocol.PROTO_NC_CHAR_REBIRTH_REJECT_CMD:
		h.handleCharRebirthRejectCmd(client, pkt)
	case protocol.PROTO_NC_ITEM_REVIVEITEMUSE_CMD:
		h.handleItemReviveItemUseCmd(client, pkt)
	case protocol.PROTO_NC_CHAR_DEPOLYMORPH_CMD:
		h.handleDepolymorphCmd(client, pkt)
	case protocol.PROTO_NC_CHAR_CHARGEDBUFF_ERASE_REQ:
		h.handleChargedBuffEraseReq(client, pkt)
	case protocol.PROTO_NC_CHAR_CLIENT_AUTO_PICK_REQ:
		h.handleAutoPickReq(client, pkt)
	case protocol.PROTO_NC_CHAR_USEITEM_MINIMON_NORMAL_ITEM_ON_REQ:
		h.handleMinimonNormalOnReq(client, pkt)
	case protocol.PROTO_NC_CHAR_USEITEM_MINIMON_NORMAL_ITEM_OFF_REQ:
		h.handleMinimonNormalOffReq(client, pkt)
	case protocol.PROTO_NC_CHAR_USEITEM_MINIMON_CHARGED_ITEM_ON_REQ:
		h.handleMinimonChargedOnReq(client, pkt)
	case protocol.PROTO_NC_CHAR_USEITEM_MINIMON_CHARGED_ITEM_OFF_REQ:
		h.handleMinimonChargedOffReq(client, pkt)
	case protocol.PROTO_NC_CT_SET_CURRENT_REQ:
		h.handleCTSetCurrentReq(client, pkt)
	case protocol.PROTO_NC_COLLECT_PEEPING_REQ:
		h.handleCollectPeepingReq(client, pkt)
	case protocol.PROTO_NC_COLLECT_CARDREGIST_REQ:
		h.handleCollectCardRegistReq(client, pkt)
	case protocol.PROTO_NC_COLLECT_BOOKMARK_REGIST_REQ:
		h.handleCollectBookmarkRegistReq(client, pkt)
	case protocol.PROTO_NC_COLLECT_REWARD_REQ:
		h.handleCollectRewardReq(client, pkt)

	// === Fase 15: Quests, NPCs/Menús, Escenarios, Tutorial, Instancias Lua (ID/KQ/GT/Wedding/HolyPromise), MiniHouse, Pets, WT y Casino ===
	case protocol.PROTO_NC_QUEST_SCRIPT_CMD_ACK:
		h.handleQuestScriptCmdAck(client, pkt)
	case protocol.PROTO_NC_QUEST_GIVE_UP_REQ:
		h.handleQuestGiveUpReq(client, pkt)
	case protocol.PROTO_NC_QUEST_CLIENT_SCENARIO_DONE_REQ:
		h.handleQuestClientScenarioDoneReq(client, pkt)
	case protocol.PROTO_NC_QUEST_SELECT_START_REQ:
		h.handleQuestSelectStartReq(client, pkt)
	case protocol.PROTO_NC_QUEST_REWARD_SELECT_ITEM_INDEX_CMD:
		h.handleQuestRewardSelectItemIndexCmd(client, pkt)
	case protocol.PROTO_NC_QUEST_START_REQ:
		h.handleQuestStartReq(client, pkt)
	case protocol.PROTO_NC_QUEST_READ_REQ:
		h.handleQuestReadReq(client, pkt)
	case protocol.PROTO_NC_MENU_SERVERMENU_ACK:
		h.handleMenuServerMenuAck(client, pkt)
	case protocol.PROTO_NC_SCENARIO_AREAENTRY_ACK:
		h.handleScenarioAreaEntryAck(client, pkt)
	case protocol.PROTO_NC_SCENARIO_AREALEAVE_ACK:
		h.handleScenarioAreaLeaveAck(client, pkt)
	case protocol.PROTO_NC_CHAR_TUTORIAL_STEP_ACK:
		h.handleCharTutorialStepAck(client, pkt)
	case protocol.PROTO_NC_INSTANCE_DUNGEON_DELETE_DUNGEON_CMD:
		if player, ok := h.getPlayer(client); ok && player != nil && player.CurrentMap != nil {
			h.DeleteInstanceDungeonByLeader(player, player.CurrentMap.EffectiveBaseMapID(), player.CurrentMap.IndunLevel)
		}
	case protocol.PROTO_NC_INSTANCE_DUNGEON_LEVEL_SELECT_MENU_ACK:
		h.handleInstanceDungeonLevelSelectMenuAck(client, pkt)
	case protocol.PROTO_NC_INSTANCE_DUNGEON_RANK_LIST_REQ:
		h.handleInstanceDungeonRankListReq(client, pkt)
	case protocol.PROTO_NC_KQ_ENTRYRESPONCE_ACK:
		h.handleKQEntryResponseAck(client, pkt)
	case protocol.PROTO_NC_GUILD_TOURNAMENT_RECALL_ENTER_REQ:
		h.handleGuildTournamentRecallEnterReq(client, pkt)
	case protocol.PROTO_NC_GUILD_TOURNAMENT_FLAGCAPTURE_REQ:
		h.handleGuildTournamentFlagCaptureReq(client, pkt)
	case protocol.PROTO_NC_GUILD_TOURNAMENT_USESKILL_REQ:
		h.handleGuildTournamentUseSkillReq(client, pkt)
	case protocol.PROTO_NC_GUILD_TOURNAMENT_DICEGAME_THROW_REQ:
		h.handleGuildTournamentDiceGameThrowReq(client, pkt)
	case protocol.PROTO_NC_GUILD_TOURNAMENT_OBSERVER_ENTER_REQ:
		h.handleGuildTournamentObserverEnterReq(client, pkt)
	case protocol.PROTO_NC_GUILD_TOURNAMENT_OBSERVER_OUT_REQ:
		h.handleGuildTournamentObserverOutReq(client, pkt)
	case protocol.PROTO_NC_ACT_WEDDING_PROPOSEREQ_REQ:
		h.handleActWeddingProposeReq(client, pkt)
	case protocol.PROTO_NC_ACT_WEDDING_PROPOSEACK_ACK:
		h.handleActWeddingProposeAckAck(client, pkt)
	case protocol.PROTO_NC_ACT_WEDDING_HALL_RESERV_REQ:
		h.handleActWeddingHallReservReq(client, pkt)
	case protocol.PROTO_NC_ACT_WEDDING_HALL_GUEST_ENTER_READY_REQ:
		h.handleActWeddingHallGuestEnterReadyReq(client, pkt)
	case protocol.PROTO_NC_ACT_WEDDING_HALL_GUEST_ENTER_REQ:
		h.handleActWeddingHallGuestEnterReq(client, pkt)
	case protocol.PROTO_NC_ACT_WEDDING_AGREEMENT_DIVORCE_REQ:
		h.handleActWeddingAgreementDivorceReq(client, pkt)
	case protocol.PROTO_NC_ACT_WEDDING_COMPULSORY_DIVORCE_REQ:
		h.handleActWeddingCompulsoryDivorceReq(client, pkt)
	case protocol.PROTO_NC_ACT_WEDDING_DIVORCE_REFUSE_CMD:
		h.handleActWeddingDivorceRefuseCmd(client, pkt)
	case protocol.PROTO_NC_CHAR_WEDDING_PARTNER_INFO_REQ:
		h.handleCharWeddingPartnerInfoReq(client, pkt)
	case protocol.PROTO_NC_HOLY_PROMISE_GET_CEN_REWARD_REQ:
		h.handleHolyPromiseGetCenRewardReq(client, pkt)
	case protocol.PROTO_NC_HOLY_PROMISE_WITHDRAW_CEN_REWARD_REQ:
		h.handleHolyPromiseWithdrawCenRewardReq(client, pkt)
	case protocol.PROTO_NC_MINIHOUSE_ACTIV_REQ:
		h.handleMiniHouseActivReq(client, pkt)
	case protocol.PROTO_NC_MINIHOUSE_BUILDING_REQ:
		h.handleMiniHouseBuildingReq(client, pkt)
	case protocol.PROTO_NC_MINIHOUSE_LOGINCOMPLETE_REQ:
		h.handleMiniHouseLoginCompleteReq(client, pkt)
	case protocol.PROTO_NC_MINIHOUSE_VISITREADY_REQ:
		h.handleMiniHouseVisitReadyReq(client, pkt)
	case protocol.PROTO_NC_MINIHOUSE_VISIT_REQ:
		h.handleMiniHouseVisitReq(client, pkt)
	case protocol.PROTO_NC_MINIHOUSE_KICKOUT_REQ:
		h.handleMiniHouseKickoutReq(client, pkt)
	case protocol.PROTO_NC_MINIHOUSE_KICKOUTCANCEL_REQ:
		h.handleMiniHouseKickoutCancelReq(client, pkt)
	case protocol.PROTO_NC_MINIHOUSE_EXIT_REQ:
		h.handleMiniHouseExitReq(client, pkt)
	case protocol.PROTO_NC_MINIHOUSE_ARRANGEMODE_REQ:
		h.handleMiniHouseArrangeModeReq(client, pkt)
	case protocol.PROTO_NC_MINIHOUSE_FUNITUREINFOCOMPLETE_REQ:
		h.handleMiniHouseFurnitureInfoCompleteReq(client, pkt)
	case protocol.PROTO_NC_MINIHOUSE_REARRANGE_REQ:
		h.handleMiniHouseRearrangeReq(client, pkt)
	case protocol.PROTO_NC_MINIHOUSE_CREATE_FURNITURE_REQ:
		h.handleMiniHouseCreateFurnitureReq(client, pkt)
	case protocol.PROTO_NC_MINIHOUSE_DELETE_FURNITURE_REQ:
		h.handleMiniHouseDeleteFurnitureReq(client, pkt)
	case protocol.PROTO_NC_MINIHOUSE_COMPULSIONMOVETO_REQ:
		h.handleMiniHouseCompulsionMoveToReq(client, pkt)
	case protocol.PROTO_NC_MINIHOUSE_MODIFY_PASSWORD_REQ:
		h.handleMiniHouseModifyPasswordReq(client, pkt)
	case protocol.PROTO_NC_MINIHOUSE_MODIFY_TITLE_REQ:
		h.handleMiniHouseModifyTitleReq(client, pkt)
	case protocol.PROTO_NC_MINIHOUSE_MODIFY_MAXENTERNUM_REQ:
		h.handleMiniHouseModifyMaxEnterNumReq(client, pkt)
	case protocol.PROTO_NC_MINIHOUSE_MODIFY_OWNERBLOG_REQ:
		h.handleMiniHouseModifyOwnerBlogReq(client, pkt)
	case protocol.PROTO_NC_MINIHOUSE_OWNERBLOG_REQ:
		h.handleMiniHouseOwnerBlogReq(client, pkt)
	case protocol.PROTO_NC_MINIHOUSE_CHAR_ACTION_REQ:
		h.handleMiniHouseCharActionReq(client, pkt)
	case protocol.PROTO_NC_MINIHOUSE_FURNITURE_EFFECT_REQ:
		h.handleMiniHouseFurnitureEffectReq(client, pkt)
	case protocol.PROTO_NC_MINIHOUSE_MODIFY_ITEM_INFO_OPEN_REQ:
		h.handleMiniHouseModifyItemInfoOpenReq(client, pkt)
	case protocol.PROTO_NC_MINIHOUSE_MODIFY_NOTIFY_REQ:
		h.handleMiniHouseModifyNotifyReq(client, pkt)
	case protocol.PROTO_NC_MINIHOUSE_PORTAL_DEL_REQ:
		h.handleMiniHousePortalDelReq(client, pkt)
	case protocol.PROTO_NC_MINIHOUSE_PORTAL_OPEN_REQ:
		h.handleMiniHousePortalOpenReq(client, pkt)
	case protocol.PROTO_NC_MINIHOUSE_PORTAL_CLOSE_REQ:
		h.handleMiniHousePortalCloseReq(client, pkt)
	case protocol.PROTO_NC_MINIHOUSE_PORTAL_EFFECT_REQ:
		h.handleMiniHousePortalEffectReq(client, pkt)
	case protocol.PROTO_NC_MINIHOUSE_FURNITURE_EMOTION_REQ:
		h.handleMiniHouseFurnitureEmotionReq(client, pkt)
	case protocol.PROTO_NC_MINIHOUSE_FURNITURE_EMOTION_CANCEL_REQ:
		h.handleMiniHouseFurnitureEmotionCancelReq(client, pkt)
	case protocol.PROTO_NC_PET_ASK_NEW_NAME_ACK:
		h.handlePetAskNewNameAck(client, pkt)
	case protocol.PROTO_NC_PET_SET_NAME_REQ:
		h.handlePetSetNameReq(client, pkt)
	case protocol.PROTO_NC_PET_SET_NAME_CANCEL_REQ:
		h.handlePetSetNameCancelReq(client, pkt)
	case xelionPetSyncReqOpCode:
		h.handleXelionPetSyncReq(client)
	case xelionPetActionReqOpCode:
		h.handleXelionPetActionReq(client, pkt)
	case xelionFishingClickProbeOpCode:
		h.handleXelionFishingClickProbe(client, pkt)
	case protocol.PROTO_NC_WT_LICENSE_REQ:
		h.handleWTLicenseReq(client, pkt)
	case protocol.PROTO_NC_DICE_TAISAI_GAME_JOIN_REQ:
		h.handleDiceTaisaiGameJoinReq(client, pkt)
	case protocol.PROTO_NC_DICE_TAISAI_GAME_LEAVE_REQ:
		h.handleDiceTaisaiGameLeaveReq(client, pkt)
	case protocol.PROTO_NC_DICE_TAISAI_EXPECT_INCOME_MONEY_REQ:
		h.handleDiceTaisaiExpectIncomeMoneyReq(client, pkt)
	case protocol.PROTO_NC_DICE_TAISAI_RECEIPT_INCOME_MONEY_REQ:
		h.handleDiceTaisaiReceiptIncomeMoneyReq(client, pkt)
	case protocol.PROTO_NC_DICE_TAISAI_GAME_MODE_CHANGE_REQ:
		h.handleDiceTaisaiGameModeChangeReq(client, pkt)
	case protocol.PROTO_NC_DICE_TAISAI_RANK_REQ:
		h.handleDiceTaisaiRankReq(client, pkt)
	case protocol.PROTO_NC_DICE_TAISAI_BETTING_REQ:
		h.handleDiceTaisaiBettingReq(client, pkt)
	case protocol.PROTO_NC_DICE_TAISAI_BETTING_CANCEL_REQ:
		h.handleDiceTaisaiBettingCancelReq(client, pkt)
	case protocol.PROTO_NC_DICE_TAISAI_DICE_ROLL_REQ:
		h.handleDiceTaisaiDiceRollReq(client, pkt)
	case protocol.PROTO_NC_DICE_TAISAI_LARGE_AMOUNT_REQ:
		h.handleDiceTaisaiLargeAmountReq(client, pkt)
	case protocol.PROTO_NC_GAMBLE_GAMBLEHOUSE_EXIT_REQ:
		h.handleGambleHouseExitReq(client, pkt)
	case protocol.PROTO_NC_GAMBLE_COIN_VIPCARD_UI_OPEN_REQ:
		h.handleGambleCoinVipCardUIOpenReq(client, pkt)
	case protocol.PROTO_NC_GAMBLE_COIN_BUY_REQ:
		h.handleGambleCoinBuyReq(client, pkt)
	case protocol.PROTO_NC_GAMBLE_COIN_SELL_REQ:
		h.handleGambleCoinSellReq(client, pkt)
	case protocol.PROTO_NC_GAMBLE_TYPE_AND_WHERE_STAND_REQ:
		h.handleGambleTypeAndWhereStandReq(client, pkt)
	case protocol.PROTO_NC_GAMBLE_DICE_TAISAI_GAME_JOIN_REQ:
		h.handleGambleDiceTaisaiGameJoinReq(client, pkt)
	case protocol.PROTO_NC_GAMBLE_DICE_TAISAI_GAME_LEAVE_REQ:
		h.handleGambleDiceTaisaiGameLeaveReq(client, pkt)
	case protocol.PROTO_NC_GAMBLE_DICE_TAISAI_ALL_RANK_REQ:
		h.handleGambleDiceTaisaiAllRankReq(client, pkt)
	case protocol.PROTO_NC_GAMBLE_DICE_TAISAI_CURR_RANK_REQ:
		h.handleGambleDiceTaisaiCurrRankReq(client, pkt)
	case protocol.PROTO_NC_GAMBLE_DICE_TAISAI_BETTING_REQ:
		h.handleGambleDiceTaisaiBettingReq(client, pkt)
	case protocol.PROTO_NC_GAMBLE_DICE_TAISAI_BETTING_CANCEL_REQ:
		h.handleGambleDiceTaisaiBettingCancelReq(client, pkt)
	case protocol.PROTO_NC_GAMBLE_DICE_TAISAI_LARGE_AMOUNT_REQ:
		h.handleGambleDiceTaisaiLargeAmountReq(client, pkt)
	case protocol.PROTO_NC_GAMBLE_SLOTMACHINE_GAME_JOIN_REQ:
		h.handleGambleSlotMachineJoinReq(client, pkt)
	case protocol.PROTO_NC_GAMBLE_SLOTMACHINE_GAME_LEAVE_REQ:
		h.handleGambleSlotMachineLeaveReq(client, pkt)
	case protocol.PROTO_NC_GAMBLE_SLOTMACHINE_START_REQ:
		h.handleGambleSlotMachineStartReq(client, pkt)
	case protocol.PROTO_NC_GAMBLE_SLOTMACHINE_STOPBUTTON_REQ:
		h.handleGambleSlotMachineStopButtonReq(client, pkt)
	case protocol.PROTO_NC_GAMBLE_SLOTMACHINE_WHEELSTOP_REQ:
		h.handleGambleSlotMachineWheelStopReq(client, pkt)
	case protocol.PROTO_NC_GAMBLE_SLOTMACHINE_JACKPOTRANKING_REQ:
		h.handleGambleSlotMachineJackpotRankingReq(client, pkt)
	case protocol.PROTO_NC_GAMBLE_SLOTMACHINE_WINRANKING_REQ:
		h.handleGambleSlotMachineWinRankingReq(client, pkt)
	// Fase 16 — Cierre 245/245 OpCodes C2S oficiales (protocolstore ShinePlayer)
	case protocol.PROTO_NC_MISC_PINGTEST_CLIENT_ZONE_DB:
		h.handleMiscPingTestClientZoneDB(client, pkt)
	case protocol.PROTO_NC_MISC_PINGTEST_TOOL_WM_CLIENT_ZONE_DB:
		h.handleMiscPingTestToolWMClientZoneDB(client, pkt)
	case protocol.PROTO_NC_MISC_SERVERPARAMETER_REQ:
		h.handleMiscServerParameterReq(client, pkt)
	case protocol.PROTO_NC_USER_NORMALLOGOUT_CMD:
		h.handleUserNormalLogoutCmd(client, pkt)
	case protocol.PROTO_NC_USER_REGISENUMBER_REQ:
		h.handleUserRegiseNumberReq(client, pkt)
	case protocol.PROTO_NC_USER_USE_BEAUTY_SHOP_CMD:
		h.handleUserUseBeautyShopCmd(client, pkt)
	case protocol.PROTO_NC_CHAR_LOGOUTREADY_CMD:
		h.handleCharLogoutReadyCmd(client, pkt)
	case protocol.PROTO_NC_CHAR_LOGOUTCANCEL_CMD:
		h.handleCharLogoutCancelCmd(client, pkt)
	case protocol.PROTO_NC_CHAR_SAVE_LINK_REQ:
		h.handleCharSaveLinkReq(client, pkt)
	case protocol.PROTO_NC_ACT_CHANGEMODE_REQ:
		h.handleActChangeModeReq(client, pkt)
	case protocol.PROTO_NC_ACT_SHOUT_CMD:
		h.handleActShoutCmd(client, pkt)
	case protocol.PROTO_NC_ACT_ROAR_REQ:
		h.handleActRoarReq(client, pkt)
	case protocol.PROTO_NC_PARTY_MEMBERINFOREQ_CMD:
		h.handlePartyMemberInfoReqCmd(client, pkt)
	case protocol.PROTO_NC_CHARSAVE_UI_STATE_SAVE_REQ:
		h.handleCharSaveUIStateSaveReq(client, pkt)
	case protocol.PROTO_NC_FRIEND_UES_FRIEND_POINT_REQ:
		h.handleFriendUseFriendPointReq(client, pkt)
	case protocol.PROTO_NC_GUILD_STORAGEOPEN_REQ:
		h.handleGuildStorageOpenReq(client, pkt)
	case protocol.PROTO_NC_ITEMDB_CLOSE_GUILD_STORAGE_CMD:
		h.handleItemDBCloseGuildStorageCmd(client, pkt)
	case protocol.PROTO_NC_GUILD_RENAME_REQ:
		h.handleGuildRenameReq(client, pkt)
	case protocol.PROTO_NC_GUILD_RETYPE_REQ:
		h.handleGuildRetypeReq(client, pkt)
	case protocol.PROTO_NC_USER_CONNECTION_CHANGE_CHAR_ID_ITEM_USE_REQ:
		h.handleUserConnectionChangeCharIDItemUseReq(client, pkt)
	case protocol.PROTO_NC_MISC_HEARTBEAT_REQ, protocol.PROTO_NC_MISC_HEARTBEAT_ACK:
		h.handleFoodEatCmd(client, pkt)
	case protocol.PROTO_NC_MISC_GAMETIME_REQ:
		// Heartbeat pong received, ignore
	default:
		log.Printf("[Zone][%s] Unhandled OpCode: 0x%04X (Header=%d, Type=%d, Len=%d)",
			client.RemoteAddr(), pkt.OpCode, pkt.Header, pkt.Type, len(pkt.Raw))
	}
}

// OnClientDisconnect cleans up player resources on TCP disconnect.
func (h *Handler) OnClientDisconnect(client *network.Client) {
	h.mu.Lock()
	player, exists := h.players[client]
	delete(h.players, client)
	h.mu.Unlock()

	if exists && player != nil {
		if player.Char != nil {
			cleanupGMPlayerState(player.Char.ID)
			cleanupPlayerSpamState(player.Char.ID)
			setZonePlayerPrison(player.Char.ID, false, time.Time{})
		}
		h.clearPendingTradeProposals(player)
		h.cancelTradeSession(player)
		h.closePlayerBooth(player)
		h.cleanupPlayerMiniHouseOnDisconnect(player)
		h.CleanupPlayerCasinoOnDisconnect(player)
		if player.CurrentMap != nil {
			// exe: 0x005589D1 (ShinePlayer::so_Unmark -> sp_KQItemDrop)
			h.sp_KQItemDrop(player)
			if h.gameLogDispatcher != nil && player.Char != nil {
				h.gameLogDispatcher.EnqueueType1(2, player.Char.ID, player.CurrentMap.MapID, player.Char.XPos, player.Char.YPos, 0)
			}
			player.CurrentMap.RemovePlayer(player)
		}

		if player.Char != nil && h.charRepo != nil {
			mapID := player.Char.TownName
			if player.CurrentMap != nil && player.CurrentMap.MapID != "" {
				mapID = player.CurrentMap.MapID
			}

			playMin := int(time.Since(player.LoginTime).Minutes())
			if playMin < 1 {
				playMin = 1
			}

			// 1. CALL p_Char_Logout oficial
			_ = h.charRepo.CharacterLogout(player.Char.ID, playMin)

			// 2. Persistencia integral de ubicación y estadísticas
			player.Char.TCharacter.Level = player.Char.Level
			player.Char.TCharacterState.HP = player.Char.CurHP
			player.Char.TCharacterState.SP = player.Char.CurSP
			player.Char.TCharacterState.HPStones = player.StonesHP
			player.Char.TCharacterState.SPStones = player.StonesSP
			player.Char.TCharacterState.Rotation = player.Rotation
			if h.isPlayerOnKQMap(player) {
				// exe: 0x004542F0 (ShinePlayer::so_SaveLocation -> p_Char_SaveLocation con 8 params KQ)
				if loginMap, loginX, loginY, _, _, _, _, ok := h.so_SaveLocation(player); ok {
					player.Char.TownName = loginMap
					player.Char.XPos = loginX
					player.Char.YPos = loginY
					player.Char.TCharacterState.XPos = loginX
					player.Char.TCharacterState.YPos = loginY
				}
			} else if IsEphemeralMap(player.CurrentMap) {
				retMap, retX, retY := SafeReturnPosForInstance(h, player, player.CurrentMap)
				if retMap != "" {
					player.Char.TownName = retMap
					player.Char.XPos = retX
					player.Char.YPos = retY
					player.Char.TCharacterState.XPos = retX
					player.Char.TCharacterState.YPos = retY
					_ = h.charRepo.SaveCharLocation(player.Char.ID, retMap, retX, retY, player.Rotation)
				}
			} else {
				player.Char.TownName = mapID
				player.Char.TCharacterState.XPos = player.Char.XPos
				player.Char.TCharacterState.YPos = player.Char.YPos
				_ = h.charRepo.SaveCharLocation(player.Char.ID, mapID, player.Char.XPos, player.Char.YPos, player.Rotation)
			}
			_ = h.charRepo.SaveCharStats(player.Char.ID, clampHP16(player.Char.CurHP), clampHP16(player.Char.CurSP), player.StonesHP, player.StonesSP)
			_ = h.charRepo.SaveCharLevelExp(player.Char.ID, int16(player.Char.Level), player.Char.TCharacterState.Exp)
			_ = h.charRepo.SaveCharMoney(player.Char.ID, player.Char.TCharacterState.Money)

			// 3. CALL usp_Char_SetRestExpExecTime oficial y persistir AbStates (tCharacterState)
			_ = h.charRepo.SetRestExpExecTime(player.Char.ID, time.Now())
			h.savePlayerAbStates(player)

			_ = h.charRepo.UpdateCharacter(player.Char)
		}

		// Persistir registro oficial de desconexión y tiempo jugado en tLogout (usp_Log_setLogout)
		if h.accountRepo != nil && player.Char != nil {
			playMin := int16(time.Since(player.LoginTime).Minutes())
			if playMin < 1 {
				playMin = 1
			}
			worldNo := player.WorldNo
			if worldNo == 0 && h.worldID != 0 {
				worldNo = h.worldID
			}
			_ = h.accountRepo.LogLogout(
				worldNo,
				player.Char.AccountID,
				player.Char.ID,
				player.Char.Job,
				player.Char.Level,
				player.Char.TCharacterState.Exp,
				playMin,
			)

			// Zone.exe nunca cierra tActiveAccountSession en Account DB; la sesión de cuenta la gobierna
			// WorldService/LoginService para permitir el retorno a Selección de Personaje y Selección de Mundo.
			log.Printf("[Zone][%s] Logout de personaje registrado en tLogout: '%s' (User: %d, Char: %d, World: %d, PlayTime: %d min, LogoutType: %d, Transfer: %v)",
				client.RemoteAddr(), player.Char.Name, player.Char.AccountID, player.Char.ID, worldNo, playMin, player.LogoutType, client.IsTransferring)
		}
	}
}

func (h *Handler) getPlayer(client *network.Client) (*ZonePlayer, bool) {
	h.mu.RLock()
	defer h.mu.RUnlock()
	p, ok := h.players[client]
	return p, ok
}

// RegisterPlayerForTest registra una sesión de jugador directamente en el Handler (para suites de auditoría).
func (h *Handler) RegisterPlayerForTest(p *ZonePlayer) {
	if p == nil || p.Client == nil {
		return
	}
	if p.OnDeath == nil {
		p.OnDeath = h.onPlayerDied
	}
	h.mu.Lock()
	h.players[p.Client] = p
	h.mu.Unlock()
}

// GetPlayerByName busca un jugador activo por su nombre.
func (h *Handler) GetPlayerByName(name string) (*ZonePlayer, bool) {
	h.mu.RLock()
	defer h.mu.RUnlock()
	for _, p := range h.players {
		if p != nil && p.Char != nil && p.Char.Name == name {
			return p, true
		}
	}
	return nil, false
}

func (h *Handler) handleTransferKey(client *network.Client, pkt *protocol.Packet) {
	req, err := protocol.Read_PROTO_NC_MAP_LOGIN_REQ(pkt.Reader)
	if err != nil {
		log.Printf("[Zone][%s] Error reading PROTO_NC_MAP_LOGIN_REQ: %v", client.RemoteAddr(), err)
		return
	}

	charName := strings.TrimRight(string(req.Chardata.Charid[:]), "\x00")
	randomID := req.Chardata.Wldmanhandle

	log.Printf("[Zone][%s] PROTO_NC_MAP_LOGIN_REQ received for character '%s' (RandomID: %d, HasChecksums: %v)",
		client.RemoteAddr(), charName, randomID, req.HasChecksums())

	// Verificación oficial binaria de DataFileCheck (Zone.exe 0x0045264b)
	if h.chkEngine != nil && req.HasChecksums() {
		var clientChecksums [49]shn.Name8
		for i := 0; i < 49; i++ {
			clientChecksums[i] = req.Checksum[i]
		}
		valid, wrongIdx := h.chkEngine.VerifyDataFiles(clientChecksums)
		if !valid {
			fileName := h.chkEngine.GetFileName(wrongIdx)
			expectedHash := h.chkEngine.GetRawHash(wrongIdx)
			clientHash := string(req.Checksum[wrongIdx][:])
			log.Printf("[Zone][%s] DataFileCheck FAILED at index %d (%s): client hash='%s', server expected='%s'",
				client.RemoteAddr(), wrongIdx, fileName, clientHash, expectedHash)

			// Persistir el incidente en tHackScanLog mediante CALL p_HackScan_AddFull oficial
			if h.accountRepo != nil {
				_ = h.accountRepo.AddHackScanLogFull(
					0,
					h.worldID,
					0,
					1, // hackType = 1 (SHN Checksum mismatch)
					client.RemoteIP(),
					charName,
					fmt.Sprintf("SHN Checksum mismatch at index %d (%s)", wrongIdx, fileName),
				)
			}

			// Error oficial en Zone.exe (0x00452727): código 0x0147 (327 decimal) + nWrongDataFileIndex (1 byte)
			failPkt := protocol.New_PROTO_NC_MAP_LOGINFAIL_ACK(0x0147, byte(wrongIdx))
			_ = client.SendPacket(failPkt)
			client.Close()
			return
		}
		log.Printf("[Zone][%s] DataFileCheck PASSED for all 49 .shn files", client.RemoteAddr())
	}

	var transfer *database.ZoneTransfer
	if h.charRepo != nil {
		var err error
		transfer, err = h.charRepo.ConsumeZoneTransfer(charName, randomID, client.RemoteIP())
		if err != nil {
			transfer, _ = h.charRepo.ConsumeZoneTransfer(charName, randomID, "")
		}
	}
	if transfer == nil && h.transfers != nil {
		var ok bool
		transfer, ok = h.transfers.ConsumeZoneTransfer(charName, randomID, pkt.Raw)
		if !ok {
			transfer = nil
		}
	}

	if transfer == nil {
		log.Printf("[Zone][%s] Transfer verification failed for '%s' (RandomID: %d)",
			client.RemoteAddr(), charName, randomID)
		errPkt := protocol.New_PROTO_NC_MAP_LOGINFAIL_ACK(4, 0) // RequestedCharacterIDNotMatching
		_ = client.SendPacket(errPkt)
		client.Close()
		return
	}

	char, err := h.charRepo.GetCharacterByName(transfer.CharName)
	if err != nil || char == nil {
		char, err = h.charRepo.GetCharacterByID(transfer.CharID)
	}

	if err != nil || char == nil {
		log.Printf("[Zone][%s] Character '%s' not found in database: %v", client.RemoteAddr(), transfer.CharName, err)
		errPkt := protocol.New_PROTO_NC_MAP_LOGINFAIL_ACK(4, 0)
		_ = client.SendPacket(errPkt)
		client.Close()
		return
	}

	var cs *combat.Store
	if h.dataStore != nil {
		cs = h.dataStore.CombatStore
	}
	player := NewZonePlayer(client, char, h.classStore, cs)
	player.WorldNo = h.worldID
	if h.charRepo != nil {
		if ap, err := h.charRepo.GetAutoPick(char.ID); err == nil {
			player.IsAutoPick = ap
		}
		if tType, tElem, tMob, err := h.charRepo.GetCurrentCharacterTitle(char.ID); err == nil && (tType != 0 || tElem != 0 || tMob != 0) {
			player.CurrentTitleType = tType
			player.CurrentTitleElement = tElem
			player.CurrentTitleMobID = tMob
		}
	}
	mapID := transfer.TargetMap
	if mapID == "" {
		mapID = char.TownName
	}
	if mapID == "" && h.fieldStore != nil {
		if f, ok := h.fieldStore.GetFieldBySerial(0); ok && f != nil {
			mapID = f.MapID
		}
	}
	if transfer.TargetX > 0 && transfer.TargetY > 0 {
		player.Char.XPos = transfer.TargetX
		player.Char.YPos = transfer.TargetY
	}
	var zMap *ZoneMap
	if h.fieldStore != nil && h.mapManager != nil && h.mapManager.ClusterManager != nil {
		if tm := h.fieldStore.TutorialMap(); tm != nil && strings.EqualFold(tm.MapID, mapID) {
			zMap = h.mapManager.ClusterManager.EnterTutorialMapCluster(h.mapManager, player)
		}
	}
	if zMap == nil {
		zMap = h.mapManager.GetOrCreateMap(mapID)
	}
	player.CurrentMap = zMap
	zMap.AssignObjectID(player)
	h.mu.Lock()
	h.players[client] = player
	h.mu.Unlock()

	client.Username = transfer.Username
	client.AccountID = transfer.AccountID
	client.Admin = transfer.Admin
	client.IsAuthenticated = true

	log.Printf("[Zone][%s] Character '%s' authenticated successfully. Dispatching In-Game Chunk...",
		client.RemoteAddr(), char.Name)

	h.sendInGameChunk(player)
}

// sendInGameChunk despacha la secuencia estricta de paquetes de entrada a Zona (cliente NA2016):
//  1. 0x1038 (PROTO_NC_CHAR_CLIENT_BASE_CMD)             - Siempre
//  2. 0x1039 (PROTO_NC_CHAR_CLIENT_SHAPE_CMD)            - Siempre
//  3. 0x103A (PROTO_NC_CHAR_CLIENT_QUEST_DOING_CMD)      - Siempre
//  4. 0x103B (PROTO_NC_CHAR_CLIENT_QUEST_DONE_CMD)       - Siempre
//  5. 0x10CE (PROTO_NC_CHAR_CLIENT_QUEST_READ_CMD)       - Siempre
//  6. 0x10D7 (PROTO_NC_CHAR_CLIENT_QUEST_REPEAT_CMD)     - Siempre
//  7. 0x103E (PROTO_NC_CHAR_CLIENT_PASSIVE_CMD)          - Siempre
//  8. 0x104A (PROTO_NC_CHAR_CLIENT_CHARGEDBUFF_CMD)      - Siempre (incondicional, 0 si está vacío)
//  9. 0x103D (PROTO_NC_CHAR_CLIENT_SKILL_CMD)            - Solo si len(activeSkills) > 0 (PartMark = 3)
//
// 10. 0x1048 (PROTO_NC_CHAR_CLIENT_GAME_CMD)             - Siempre
// 11. 0x1047 (PROTO_NC_CHAR_CLIENT_ITEM_CMD, Box 8)      - Solo si len > 0 (Equip)
// 12. 0x1047 (PROTO_NC_CHAR_CLIENT_ITEM_CMD, Box 9)      - Solo si len > 0 (Inven)
// 13. 0x1047 (PROTO_NC_CHAR_CLIENT_ITEM_CMD, Box 12)     - Solo si len > 0 (House)
// 14. 0x1047 (PROTO_NC_CHAR_CLIENT_ITEM_CMD, Box 15)     - Siempre (ActionItem, incluso vacío)
// 15. 0x1049 (PROTO_NC_CHAR_CLIENT_CHARTITLE_CMD)        - Siempre
// 16. 0x3801/0x3802/0x3803 (Card Regist)                 - Solo si tiene cartas registradas
// 17. 0x1802 (PROTO_NC_MAP_LOGIN_ACK)                    - Siempre (último paquete del bloque)
func (h *Handler) sendInGameChunk(p *ZonePlayer) {
	// Cargar skills aprendidas antes de recalcular equipo/pasivas para que 0x1038 y MaxSP reflejen pasivas (cpl_RecalcParam)
	if h.charRepo != nil && p.Char != nil {
		if preSkills, err := h.charRepo.GetCharacterSkills(p.Char.ID); err == nil {
			p.SyncLearnedSkills(preSkills)
		}
	}
	// Recalcular equipo/opciones/pasivas y acotar CurHP/CurSP a MaxHP/MaxSP reales antes de emitir 0x1038 y 0x1802
	h.recalcPlayerEquipStatsFromDB(p)
	if p.Char != nil {
		if maxHP := int(p.EffectiveMaxHP()); maxHP > 0 && p.Char.CurHP > maxHP {
			p.Char.CurHP = maxHP
		}
		if maxSP := int(p.EffectiveMaxSP()); maxSP > 0 && p.Char.CurSP > maxSP {
			p.Char.CurSP = maxSP
		}
	}

	// 1. 0x1038 - PROTO_NC_CHAR_CLIENT_BASE_CMD (Siempre, wire len = 107, payload = 105)
	infoPkt := protocol.NewPacketWriter(protocol.PROTO_NC_CHAR_CLIENT_BASE_CMD)
	p.WriteDetailedInfo(infoPkt)
	_ = p.Client.SendPacket(infoPkt)

	// 2. 0x1039 - PROTO_NC_CHAR_CLIENT_SHAPE_CMD (Siempre, wire len = 6, payload = 4)
	lookPkt := protocol.NewPacketWriter(protocol.PROTO_NC_CHAR_CLIENT_SHAPE_CMD)
	p.WriteLook(lookPkt)
	_ = p.Client.SendPacket(lookPkt)

	// 3-6. Quests (Doing, Done, Read, Repeat) cargadas 100% desde MySQL (tQuest / tQuestTimes)
	var doingList []*database.QuestData
	var repeatList []*database.QuestData
	var doneQuests []int
	if h.charRepo != nil && p.Char != nil {
		allQuests, _ := h.charRepo.GetCharacterQuests(p.Char.ID)
		for _, q := range allQuests {
			switch q.Status {
			case 1:
				doingList = append(doingList, q)
			case 3:
				repeatList = append(repeatList, q)
			}
		}
		doneQuests, _ = h.charRepo.GetCharacterDoneQuests(p.Char.ID)
	}

	// 3. 0x103A - PROTO_NC_CHAR_CLIENT_QUEST_DOING_CMD
	questsBusy := protocol.NewPacketWriter(protocol.PROTO_NC_CHAR_CLIENT_QUEST_DOING_CMD)
	questsBusy.WriteUint32(uint32(p.Char.ID))
	questsBusy.WriteByte(1)                    // bNeedClear = 1
	questsBusy.WriteByte(byte(len(doingList))) // nNumOfDoingQuest
	for _, q := range doingList {
		questsBusy.WriteUint16(uint16(q.QuestNo))
		if len(q.Data) >= 30 {
			questsBusy.WriteBytes(q.Data[:30])
		} else {
			questsBusy.WriteBytes(q.Data)
			questsBusy.Fill(30-len(q.Data), 0)
		}
	}
	_ = p.Client.SendPacket(questsBusy)

	// 4. 0x103B - PROTO_NC_CHAR_CLIENT_QUEST_DONE_CMD (wire len = 14 + N*10; PLAYER_QUEST_DONE_INFO = 10B: u16 ID + i64 tEndTime)
	questsDone := protocol.NewPacketWriter(protocol.PROTO_NC_CHAR_CLIENT_QUEST_DONE_CMD)
	questsDone.WriteUint32(uint32(p.Char.ID))
	questsDone.WriteUint16(uint16(len(doneQuests)))      // nTotalDoneQuest
	questsDone.WriteUint16(uint16(len(doneQuests) * 10)) // nTotalDoneQuestSize (10 bytes por PLAYER_QUEST_DONE_INFO)
	questsDone.WriteUint16(uint16(len(doneQuests)))      // nDoneQuestCount
	questsDone.WriteUint16(0)                            // nIndex
	for _, qID := range doneQuests {
		questsDone.WriteUint16(uint16(qID))
		questsDone.WriteUint64(0) // tEndTime (__int64)
	}
	_ = p.Client.SendPacket(questsDone)

	// 5. 0x10CE - PROTO_NC_CHAR_CLIENT_QUEST_READ_CMD (Siempre, wire len = 8, payload = 6)
	questsRead := protocol.NewPacketWriter(protocol.PROTO_NC_CHAR_CLIENT_QUEST_READ_CMD)
	questsRead.WriteUint32(uint32(p.Char.ID))
	questsRead.WriteUint16(0) // nNumOfReadQuest = 0
	_ = p.Client.SendPacket(questsRead)

	// 6. 0x10D7 - PROTO_NC_CHAR_CLIENT_QUEST_REPEAT_CMD (Siempre, wire len = 8, payload = 6)
	questsRepeat := protocol.NewPacketWriter(protocol.PROTO_NC_CHAR_CLIENT_QUEST_REPEAT_CMD)
	questsRepeat.WriteUint32(uint32(p.Char.ID))
	questsRepeat.WriteUint16(uint16(len(repeatList))) // nNumOfRepeatQuest
	for _, q := range repeatList {
		questsRepeat.WriteUint16(uint16(q.QuestNo))
		if len(q.Data) >= 30 {
			questsRepeat.WriteBytes(q.Data[:30])
		} else {
			questsRepeat.WriteBytes(q.Data)
			questsRepeat.Fill(30-len(q.Data), 0)
		}
	}
	_ = p.Client.SendPacket(questsRepeat)

	// 7. 0x103E - PROTO_NC_CHAR_CLIENT_PASSIVE_CMD (Siempre; en tSkill las pasivas tienen offset +0x7530)
	var activeSkills []*database.CharacterSkill
	var passiveSkills []*database.CharacterSkill
	if h.charRepo != nil && p.Char != nil {
		skills, _ := h.charRepo.GetCharacterSkills(p.Char.ID)
		p.SyncLearnedSkills(skills)
		for _, sk := range skills {
			if sk.SkillNo >= PassiveSkillIDOffset {
				passiveSkills = append(passiveSkills, sk)
			} else {
				activeSkills = append(activeSkills, sk)
			}
		}
	}

	passiveSkillsPkt := protocol.NewPacketWriter(protocol.PROTO_NC_CHAR_CLIENT_PASSIVE_CMD)
	passiveSkillsPkt.WriteUint16(uint16(len(passiveSkills)))
	for _, ps := range passiveSkills {
		// El cliente espera el ID base de PassiveSkill.shn (< 0x3E8 = 1000, Zone.exe cpl_Store VA 0x00447B23)
		passiveSkillsPkt.WriteUint16(ps.SkillNo - PassiveSkillIDOffset)
	}
	_ = p.Client.SendPacket(passiveSkillsPkt)

	// 8. 0x104A - PROTO_NC_CHAR_CLIENT_CHARGEDBUFF_CMD (CRÍTICO: Siempre, incondicional)
	var chargedBuffs []*database.ChargedBuffData
	if h.charRepo != nil && p.Char != nil {
		chargedBuffs, _ = h.charRepo.GetChargedBuffs(p.Char.ID)
	}
	now := time.Now()
	p.ActiveChargedBuffs = make(map[uint32]*database.ChargedBuffData)
	var activeBuffs []*database.ChargedBuffData
	for _, buff := range chargedBuffs {
		if buff == nil {
			continue
		}
		if !buff.EndDate.IsZero() && !buff.EndDate.After(now) {
			if h.charRepo != nil && p.Char != nil {
				_ = h.charRepo.DelChargedBuff(p.Char.ID, buff.Key)
			}
			continue
		}
		cp := *buff
		p.ActiveChargedBuffs[uint32(buff.Key)] = &cp
		activeBuffs = append(activeBuffs, &cp)
	}
	buffPkt := protocol.NewPacketWriter(protocol.PROTO_NC_CHAR_CLIENT_CHARGEDBUFF_CMD)
	buffPkt.WriteUint16(uint16(len(activeBuffs))) // 0 si no tiene buffs (2 bytes de payload)
	for _, buff := range activeBuffs {
		useDT := buff.UseDate
		if useDT.IsZero() {
			useDT = now
		}
		useSDT := EncodeShineDateTime(useDT)
		endSDT := ShineDateTimePermanent
		if !buff.EndDate.IsZero() {
			endSDT = EncodeShineDateTime(buff.EndDate)
		}
		// PROTO_CHARGEDBUFF_INFO (14B, Fiesta.bin.asm 0x006d2540 / 0x004d9fa0):
		// +0x00 uint32 ChargedBuffKey, +0x04 uint16 ChargedBuffID (Handle),
		// +0x06 uint32 UseDate (ShineDateTime), +0x0A uint32 EndDate (ShineDateTime)
		buffPkt.WriteUint32(uint32(buff.Key))
		buffPkt.WriteUint16(uint16(buff.ID))
		buffPkt.WriteUint32(useSDT)
		buffPkt.WriteUint32(endSDT)
	}
	_ = p.Client.SendPacket(buffPkt)
	if len(p.ActiveChargedBuffs) > 0 {
		h.recalcPlayerChargedBuffs(p)
	}

	// 9. 0x103D - PROTO_NC_CHAR_CLIENT_SKILL_CMD (Solo si tiene skills activas, con PartMark = 3)
	if len(activeSkills) > 0 {
		restEmpow := p.MaxEmpowerPoints() - p.TotalEmpowerUsed()
		if restEmpow < 0 {
			restEmpow = 0
		}
		if restEmpow > 255 {
			restEmpow = 255
		}
		skillPkt := protocol.NewPacketWriter(protocol.PROTO_NC_CHAR_CLIENT_SKILL_CMD)
		skillPkt.WriteByte(byte(restEmpow))             // restempow (1 byte)
		skillPkt.WriteByte(3)                           // PartMark = 3 (first=1 | last=1, 1 byte)
		skillPkt.WriteUint16(uint16(len(activeSkills))) // nMaxNum (2 bytes)
		skillPkt.WriteUint32(uint32(p.Char.ID))         // chrregnum (4 bytes)
		skillPkt.WriteUint16(uint16(len(activeSkills))) // number (2 bytes)
		for _, sk := range activeSkills {
			empow := uint16(sk.SkillPowerDemage&0x0F) |
				(uint16(sk.SkillPowerSP&0x0F) << 4) |
				(uint16(sk.SkillPowerKeepTime&0x0F) << 8) |
				(uint16(sk.SkillPowerCoolTime&0x0F) << 12)
			skillPkt.WriteUint16(sk.SkillNo)               // skillid (2 bytes)
			skillPkt.WriteUint32(uint32(sk.SkillCoolTime)) // cooltime (4 bytes)
			skillPkt.WriteUint16(empow)                    // empow (2 bytes: 4 nibbles dmg/sp/keep/cool)
			skillPkt.WriteUint32(uint32(sk.SkillExp))      // mastery (4 bytes)
		}
		_ = p.Client.SendPacket(skillPkt)
	}

	// 10. 0x1048 - PROTO_NC_CHAR_CLIENT_GAME_CMD (Siempre, wire len = 6, payload = 4)
	partyNo := uint16(0xFFFF)
	raidNo := uint16(0xFFFF)
	if h.charRepo != nil && p.Char != nil {
		_, _ = h.charRepo.GetCharacterOptions(p.Char.ID)
		if savedStates, err := h.charRepo.GetCharacterStates(p.Char.ID); err == nil && len(savedStates) > 0 {
			h.restorePlayerAbStates(p, savedStates)
		}
		if cds, err := h.charRepo.GetItemActionCoolTime(p.Char.ID); err == nil && len(cds) > 0 {
			if p.ItemCooldowns == nil {
				p.ItemCooldowns = make(map[uint16]time.Time)
			}
			nowCD := time.Now()
			for _, cd := range cds {
				if cd != nil && cd.EndTime.After(nowCD) {
					p.ItemCooldowns[uint16(cd.ActionGroup)] = cd.EndTime
				}
			}
		}
		_, _ = h.charRepo.GetRestExpExecTime(p.Char.ID)
		if ptNo, _, _, err := h.charRepo.GetPartyByChar(p.Char.ID); err == nil && ptNo > 0 {
			partyNo = uint16(ptNo)
		}
	}
	gamePkt := protocol.NewPacketWriter(protocol.PROTO_NC_CHAR_CLIENT_GAME_CMD)
	gamePkt.WriteUint16(partyNo)
	gamePkt.WriteUint16(raidNo)
	_ = p.Client.SendPacket(gamePkt)

	// 11-14. 0x1047 - PROTO_NC_CHAR_CLIENT_ITEM_CMD:
	// - Box 8 (Equip):      Solo si len > 0
	// - Box 9 (Inven):      Solo si len > 0
	// - Box 12 (House):     Solo si len > 0
	// - Box 15 (ActionItem): Siempre (incluso vacío: numofitem=0, box=15, flag=1)
	var charItems []*database.Item
	if h.charRepo != nil && p.Char != nil {
		charItems, _ = h.charRepo.GetCharacterItems(p.Char.ID)
	}
	itemsByBox := make(map[uint8][]*database.Item)
	for _, it := range charItems {
		boxType := it.StorageType
		if boxType == 0 {
			boxType = 8
		}
		itemsByBox[boxType] = append(itemsByBox[boxType], it)
		if boxType == 8 {
			if p.Char.Equips == nil {
				p.Char.Equips = make(map[byte]uint16)
			}
			p.Char.Equips[byte(it.Storage)] = it.ItemID
		}
	}

	sendItemBox := func(box uint8, items []*database.Item, sendIfEmpty bool) {
		if len(items) == 0 {
			if !sendIfEmpty {
				return
			}
			itemPkt := protocol.NewPacketWriter(protocol.PROTO_NC_CHAR_CLIENT_ITEM_CMD)
			itemPkt.WriteByte(0)   // numofitem = 0
			itemPkt.WriteByte(box) // box
			itemPkt.WriteByte(1)   // flag = 1
			_ = p.Client.SendPacket(itemPkt)
			return
		}
		// Chunk en bloques <= 144 para que numofitem (uint8) nunca desborde (ej. Box 18 hasta 288 slots).
		const maxPerPkt = 144
		for start := 0; start < len(items); start += maxPerPkt {
			end := start + maxPerPkt
			if end > len(items) {
				end = len(items)
			}
			chunk := items[start:end]
			itemPkt := protocol.NewPacketWriter(protocol.PROTO_NC_CHAR_CLIENT_ITEM_CMD)
			itemPkt.WriteByte(byte(len(chunk))) // numofitem
			itemPkt.WriteByte(box)              // box
			flag := byte(1)
			if end < len(items) {
				flag = 0
			}
			itemPkt.WriteByte(flag)
			for _, it := range chunk {
				loc := (uint16(box) << 10) | (uint16(it.Storage) & 0x03FF)
				attrBuf := h.buildItemAttrFromDB(it)
				dataSize := byte(2 + 2 + len(attrBuf))
				itemPkt.WriteByte(dataSize)    // datasize: 2 (location) + 2 (itemid) + len(attr)
				itemPkt.WriteUint16(loc)       // location: ITEM_INVEN (uint16 bitfield: (box << 10) | slot)
				itemPkt.WriteUint16(it.ItemID) // ItemID
				itemPkt.WriteBytes(attrBuf)    // attr: dynamic payload emulating iac_fill2buffer
			}
			_ = p.Client.SendPacket(itemPkt)
		}
	}

	// 11. 0x1047 (Box 8: Equip) - Solo si len > 0 (ordenado ascendente: clásicos 0..29 antes de Vanity 30..44)
	sort.Slice(itemsByBox[8], func(i, j int) bool {
		return itemsByBox[8][i].Storage < itemsByBox[8][j].Storage
	})
	sendItemBox(8, itemsByBox[8], false)
	// 12. 0x1047 (Box 9: Inven) - Solo si len > 0
	sendItemBox(9, itemsByBox[9], false)
	// 13. 0x1047 (Box 12: House) - Garantizar que todo personaje tenga Casa Hongo default (House_MushRoom, ItemID=31000)
	//     en Box 12 (slot 0 si está vacío, o primer slot libre >= 11 si ya tiene otro diseño equipado en slot 0)
	//     para que siempre pueda volver al hongo default desde el menú de diseños.
	if h.charRepo != nil && p.Char != nil {
		const defaultMushroomItemID = 31000 // House_MushRoom en ItemInfo.shn (Class 18)
		hasMushroom := false
		usedBox12 := make(map[int16]bool, len(itemsByBox[12]))
		for _, it := range itemsByBox[12] {
			usedBox12[it.Storage] = true
			if it.ItemID == defaultMushroomItemID {
				hasMushroom = true
			}
		}
		if !hasMushroom {
			targetSlot := int16(0)
			if usedBox12[0] {
				targetSlot = -1
				for s := int16(11); s < 35; s++ {
					if !usedBox12[s] {
						targetSlot = s
						break
					}
				}
			}
			if targetSlot >= 0 {
				mushItem := &database.Item{
					ItemKey:     time.Now().UnixNano(),
					Owner:       p.Char.ID,
					ItemID:      defaultMushroomItemID,
					StorageType: 12,
					Storage:     targetSlot,
					Flags:       1,
				}
				if err := h.charRepo.CreateItem(mushItem); err == nil {
					itemsByBox[12] = append(itemsByBox[12], mushItem)
				}
			}
		}
	}
	sendItemBox(12, itemsByBox[12], false)
	// 14. 0x1047 (Box 15: ActionItem) - Siempre (incluso vacío)
	sendItemBox(15, itemsByBox[15], true)
	// 14b. 0x1047 (Box 18: Void Storage / CSInvent) - Solo si len > 0
	sendItemBox(18, itemsByBox[18], false)

	// 15. 0x1049 - PROTO_NC_CHAR_CLIENT_CHARTITLE_CMD (Siempre, wire len = 8, payload = 6)
	var unlockedTitles []*database.CharacterTitleData
	if h.charRepo != nil && p.Char != nil {
		allTitles, _ := h.charRepo.GetCharacterTitles(p.Char.ID)
		for _, t := range allTitles {
			if t != nil && t.ElementNo != TitleElementLocked {
				unlockedTitles = append(unlockedTitles, t)
			}
		}
	}
	titlesPkt := protocol.NewPacketWriter(protocol.PROTO_NC_CHAR_CLIENT_CHARTITLE_CMD)
	titlesPkt.WriteByte(p.CurrentTitleType)            // CurrentTitle
	titlesPkt.WriteByte(p.CurrentTitleElement)         // CurrentTitleElement
	titlesPkt.WriteUint16(p.CurrentTitleMobID)         // CurrentTitleMobID
	titlesPkt.WriteUint16(uint16(len(unlockedTitles))) // NumOfTitle
	for _, t := range unlockedTitles {
		titlesPkt.WriteByte(byte(t.TitleType))
		titlesPkt.WriteByte(t.ElementNo)
	}
	_ = p.Client.SendPacket(titlesPkt)

	// 16. 0x1802 - PROTO_NC_MAP_LOGIN_ACK (CRÍTICO: Absolutamente el último paquete del bloque)
	// Nota: 0x10E4/0x10E7/0x10EA (Colección de Cartas) se envían en handleClientReady porque
	// Fiesta.bin.asm (0x0049cbb6) descarta el paquete si CardCollectUI ([EBX+0x1314]) aún es NULL.
	extraPkt := protocol.NewPacketWriter(protocol.PROTO_NC_MAP_LOGIN_ACK)
	p.WriteDetailedInfoExtra(extraPkt, false)
	_ = p.Client.SendPacket(extraPkt)
}

func (h *Handler) handleClientReady(client *network.Client, pkt *protocol.Packet) {
	player, ok := h.getPlayer(client)
	if !ok || player == nil || player.CurrentMap == nil {
		return
	}

	log.Printf("[Zone][%s] ClientReady received from '%s'. Spawning into '%s' (MapID: %s, Serial: %d)...",
		client.RemoteAddr(), player.Char.Name, player.CurrentMap.Name, player.CurrentMap.MapID, player.CurrentMap.ID)

	// Zone.exe sp_NC_MAP_LOGINCOMPLETE_CMD @ 0x004435CE..0x00444824:
	// SubLayer, ImmortalSec (0x123), 0x1827, 0x1828/0x1812/0x1818, 0x182B, 0x182C
	SendMapModePacketsOnLoginComplete(h, player)

	// Add player to map and broadcast spawn
	player.CurrentMap.AddPlayer(player)

	// Re-invocar mascota automáticamente si venía de un portal/LINK_RESUMMON (0x4033 / 0xD412)
	h.TryPetLinkResummonOnMapLogin(player)

	// Fiesta.bin.asm 0x004a4420: enviar PROTO_NC_MISC_SERVER_TIME_NOTIFY_CMD (0x0849, 37B)
	// para inicializar dat_a80918 (struct tm del servidor, usado por tooltips de ítems temporales).
	h.sendServerTimeNotify(client, time.Now())

	// Sincronizar tamaño de slots de Booth al entrar al mapa (Zone.exe so_ply_StreetBoothSlot = MiniHouse.Slot + AddShopSlot, máx 20)
	h.sendBoothSlotSize(player)

	// Fiesta.bin.asm 0x0049cbb0 / 0x0049cc30 / 0x0049cc90: enviar 0x10E4/0x10E7/0x10EA
	// una vez que el cliente inicializó CardCollectUI ([EBX + 0x1314] != NULL tras 0x1802).
	h.sendPlayerCollectionOnLogin(player)
	h.ApplyCharacterTitleState(player)

	// Zone.exe aeo_InformAfterLogin (VA 0x00409A20): notificar buffs persistidos (0x242A) tras LOGINCOMPLETE
	h.sendAbStateInformAfterLogin(player)

	// Zone.exe sp_NC_MAP_LOGINCOMPLETE_CMD @ 0x00443DC3 -> 0x0058BD10: enviar PROTO_NC_CHAR_STAT_REMAINPOINT_CMD (0x105B)
	h.sendRemainStatPoints(player)
	// Zone.exe @ 0x00504029..0x00504146: poblar Ventana de Estado Libre (0x12..0x1B vía 0x1035)
	sendPlayerFreeStatParams(player)
	// Zone.exe so_ply_SendSellItemInfo_Client (0x00537970): restaurar lista de recompra (0x305B)
	h.restoreAndSendRepurchaseList(player)

	// exe: 0x00443922..0x00444034 (sp_NC_MAP_LOGINCOMPLETE_CMD KQ hooks) y sp_EscapeFromEmptyID (0x00440910)
	h.onPlayerMapLoginCompleteKQ(player)
	EscapeFromEmptyID(h, player)

	// Loguear entrada de mapa en GameLog Tipo 1 (nType = 1 para ingreso)
	if h.gameLogDispatcher != nil && player.Char != nil {
		h.gameLogDispatcher.EnqueueType1(1, player.Char.ID, player.CurrentMap.MapID, player.Char.XPos, player.Char.YPos, 0)
	}
}

// sendServerTimeNotify envía PROTO_NC_MISC_SERVER_TIME_NOTIFY_CMD (0x0849, 37B):
// 36 bytes de C struct tm (9 x int32: sec, min, hour, mday, mon[0..11], year-1900, wday[0..6], yday[0..365], isdst)
// + 1 byte nTimeZone (int8). Inicializa dat_a80918 en Fiesta.bin (0x004a4420) para tooltips de ítems temporales.
func (h *Handler) sendServerTimeNotify(client *network.Client, now time.Time) {
	if client == nil {
		return
	}
	isDST := int32(0)
	if now.IsDST() {
		isDST = 1
	}
	_, offsetSec := now.Zone()
	tzHours := int8(offsetSec / 3600)

	pw := protocol.NewPacketWriter(protocol.PROTO_NC_MISC_SERVER_TIME_NOTIFY_CMD)
	pw.WriteInt32(int32(now.Second()))
	pw.WriteInt32(int32(now.Minute()))
	pw.WriteInt32(int32(now.Hour()))
	pw.WriteInt32(int32(now.Day()))
	pw.WriteInt32(int32(now.Month() - 1))
	pw.WriteInt32(int32(now.Year() - 1900))
	pw.WriteInt32(int32(now.Weekday()))
	pw.WriteInt32(int32(now.YearDay() - 1))
	pw.WriteInt32(isDST)
	pw.WriteByte(byte(tzHours))
	_ = client.SendPacket(pw)
}

func (h *Handler) handleWalk(client *network.Client, pkt *protocol.Packet) {
	player, ok := h.getPlayer(client)
	if !ok || player == nil || player.CurrentMap == nil {
		return
	}

	oldX, err := pkt.Reader.ReadInt32()
	if err != nil {
		return
	}
	oldY, _ := pkt.Reader.ReadInt32()
	newX, _ := pkt.Reader.ReadInt32()
	newY, _ := pkt.Reader.ReadInt32()

	h.abortNonMovingCastOnMove(player)
	player.CurrentMap.MovePlayer(player, int(oldX), int(oldY), int(newX), int(newY), true)
}

func (h *Handler) handleRun(client *network.Client, pkt *protocol.Packet) {
	player, ok := h.getPlayer(client)
	if !ok || player == nil || player.CurrentMap == nil {
		return
	}

	oldX, err := pkt.Reader.ReadInt32()
	if err != nil {
		return
	}
	oldY, _ := pkt.Reader.ReadInt32()
	newX, _ := pkt.Reader.ReadInt32()
	newY, _ := pkt.Reader.ReadInt32()

	h.abortNonMovingCastOnMove(player)
	player.CurrentMap.MovePlayer(player, int(oldX), int(oldY), int(newX), int(newY), false)
}

// handleMoveWalk implementa sp_NC_ACT_MOVEWALK_CMD (0x2017) según Zone.pdb (RVA 0x56C60):
// Lee PROTO_NC_ACT_MOVEWALK_CMD (from: SHINE_XY_TYPE 8B, to: SHINE_XY_TYPE 8B) y transmite 0x2018 (PROTO_NC_ACT_SOMEONEMOVEWALK_CMD).
func (h *Handler) handleMoveWalk(client *network.Client, pkt *protocol.Packet) {
	player, ok := h.getPlayer(client)
	if !ok || player == nil || player.CurrentMap == nil {
		return
	}

	fromX, err := pkt.Reader.ReadInt32()
	if err != nil {
		return
	}
	fromY, _ := pkt.Reader.ReadInt32()
	toX, _ := pkt.Reader.ReadInt32()
	toY, _ := pkt.Reader.ReadInt32()

	if fromX == toX && fromY == toY {
		player.CurrentMap.StopPlayer(player, int(fromX), int(fromY))
		return
	}

	h.abortNonMovingCastOnMove(player)
	player.CurrentMap.MovePlayerCmd(player, int(fromX), int(fromY), int(toX), int(toY), true)
}

// handleMoveRun implementa sp_NC_ACT_MOVERUN_CMD (0x2019) según Zone.pdb (RVA 0x56FD0):
// Lee PROTO_NC_ACT_MOVERUN_CMD (from: SHINE_XY_TYPE 8B, to: SHINE_XY_TYPE 8B) y transmite 0x201A (PROTO_NC_ACT_SOMEONEMOVERUN_CMD).
func (h *Handler) handleMoveRun(client *network.Client, pkt *protocol.Packet) {
	player, ok := h.getPlayer(client)
	if !ok || player == nil || player.CurrentMap == nil {
		return
	}

	fromX, err := pkt.Reader.ReadInt32()
	if err != nil {
		return
	}
	fromY, _ := pkt.Reader.ReadInt32()
	toX, _ := pkt.Reader.ReadInt32()
	toY, _ := pkt.Reader.ReadInt32()

	if fromX == toX && fromY == toY {
		player.CurrentMap.StopPlayer(player, int(fromX), int(fromY))
		return
	}

	h.abortNonMovingCastOnMove(player)
	player.CurrentMap.MovePlayerCmd(player, int(fromX), int(fromY), int(toX), int(toY), false)
}

func (h *Handler) handleStop(client *network.Client, pkt *protocol.Packet) {
	player, ok := h.getPlayer(client)
	if !ok || player == nil || player.CurrentMap == nil {
		return
	}

	newX, err := pkt.Reader.ReadInt32()
	if err != nil {
		return
	}
	newY, _ := pkt.Reader.ReadInt32()

	player.CurrentMap.StopPlayer(player, int(newX), int(newY))
}

func (h *Handler) handleJump(client *network.Client, pkt *protocol.Packet) {
	player, ok := h.getPlayer(client)
	if !ok || player == nil || player.CurrentMap == nil {
		return
	}

	player.CurrentMap.JumpPlayer(player)
}

// handleEmoticon maneja 0x2020 (PROTO_NC_ACT_EMOTICON_CMD -> sp_NC_ACT_EMOTICON_CMD / sp_DoEmotion en Zone.pdb).
// Lee PROTO_NC_ACT_EMOTICON_CMD (emoticonid: uint8, 1 byte) y transmite 0x2021 (PROTO_NC_ACT_SOMEONEEMOTICON_CMD).
func (h *Handler) handleEmoticon(client *network.Client, pkt *protocol.Packet) {
	player, ok := h.getPlayer(client)
	if !ok || player == nil || player.CurrentMap == nil {
		return
	}

	emoticonID, err := pkt.Reader.ReadByte()
	if err != nil {
		return
	}

	player.CurrentMap.EmoticonPlayer(player, emoticonID)
	h.NotifyPetMasterEmoticon(player)
}

// handleEmoticonStop maneja 0x2022 (PROTO_NC_ACT_EMOTICONSTOP_CMD -> sp_NC_ACT_EMOTICONSTOP_CMD en Zone.pdb).
// Lee STOPEMOTICON_DESCRIPT (emoticonid: uint8 1B, emoticonframe: uint16 2B) y transmite 0x2023 (PROTO_NC_ACT_SOMEONEEMOTICONSTOP_CMD).
func (h *Handler) handleEmoticonStop(client *network.Client, pkt *protocol.Packet) {
	player, ok := h.getPlayer(client)
	if !ok || player == nil || player.CurrentMap == nil {
		return
	}

	emoticonID, err := pkt.Reader.ReadByte()
	if err != nil {
		return
	}
	emoticonFrame, err := pkt.Reader.ReadUint16()
	if err != nil {
		return
	}

	player.CurrentMap.EmoticonStopPlayer(player, emoticonID, emoticonFrame)
}

func (h *Handler) handleChatNormal(client *network.Client, pkt *protocol.Packet) {
	player, ok := h.getPlayer(client)
	if !ok || player == nil || player.CurrentMap == nil {
		return
	}

	// PROTO_NC_ACT_CHAT_REQ (0x2001): uint8 itemLinkDataCount + uint8 len + char content[len] + itemLinkData[count*103]
	itemLinkCount, err := pkt.Reader.ReadByte()
	if err != nil {
		return
	}
	textLen, err := pkt.Reader.ReadByte()
	if err != nil || (textLen == 0 && itemLinkCount == 0) {
		return
	}

	var text string
	if textLen > 0 {
		rawText, err := pkt.Reader.ReadString(int(textLen))
		if err != nil {
			return
		}
		text = rawText
		if itemLinkCount == 0 {
			text = strings.TrimSpace(rawText)
		}
	}

	var linkData []byte
	if itemLinkCount > 0 {
		const itemLinkEntrySize = 103 // imul edx, edx, 0x67 en Zone.exe (so_Chat @ 0x458d7f)
		expected := int(itemLinkCount) * itemLinkEntrySize
		if pkt.Reader.Remaining() < expected {
			return
		}
		linkData, err = pkt.Reader.ReadBytes(expected)
		if err != nil {
			return
		}
	}

	trimmed := strings.TrimSpace(text)
	if !isZoneGM(player) && !CanMapChat(player.CurrentMap) && !strings.HasPrefix(trimmed, "&") {
		return
	}
	if trimmed == "" && itemLinkCount == 0 {
		return
	}
	if trimmed != "" {
		h.NotifyPetMasterCalled(player, trimmed)
	}

	//Arreglo de Chat & cuando no sos GM
	if strings.HasPrefix(trimmed, "&") {
		if itemLinkCount == 0 && player.Char != nil && player.Char.AdminLevel > 0 {
			h.handleGMCommand(player, trimmed)
		}
		return
	}

	// Bloqueo de chat si el jugador está en prisión o bajo sanción anti-spam (SpamerPenalty*.shn)
	if player.Char != nil && !isZoneGM(player) {
		if isZonePlayerInPrison(player.Char.ID) {
			h.sendPlayerNotice(player, "Chat is restricted while in prison.")
			return
		}
		if blocked, _ := h.checkAndRecordChatSpam(player, time.Now()); blocked {
			return
		}
	}

	log.Printf("[Zone][Chat][%s] %s: %s (links=%d)", player.CurrentMap.Name, player.Char.Name, trimmed, itemLinkCount)

	color := byte(0x2A) // Normal chat color
	if isZoneGM(player) {
		color = 0x03 // GM gold color
	}

	player.CurrentMap.NormalChatWithLinks(player, text, color, itemLinkCount, linkData)
}

func (h *Handler) handleBeginRest(client *network.Client, pkt *protocol.Packet) {
	player, ok := h.getPlayer(client)
	if !ok || player == nil || player.CurrentMap == nil {
		return
	}

	// Validar distancia mínima a NPCs / otras tiendas (Zone.exe sp_NC_ACT_PITCHTENT_REQ @ 0x00457877 -> 0x0A83 "You cannot rest near NPCs")
	if player.Char != nil {
		px, py := player.GetPosition()
		tooClose := false
		player.CurrentMap.mu.RLock()
		for _, npc := range player.CurrentMap.npcs {
			dx := int64(px) - int64(npc.X)
			dy := int64(py) - int64(npc.Y)
			if dx*dx+dy*dy < 150*150 {
				tooClose = true
				break
			}
		}
		if !tooClose {
			for _, other := range player.CurrentMap.players {
				if other != nil && other != player && (other.State == 4 || other.State == 5) {
					ox, oy := other.GetPosition()
					dx := int64(px - ox)
					dy := int64(py - oy)
					if dx*dx+dy*dy < 50*50 {
						tooClose = true
						break
					}
				}
			}
		}
		player.CurrentMap.mu.RUnlock()
		if tooClose {
			pw := protocol.NewPacketWriter(protocol.PROTO_NC_ACT_PITCHTENT_ACK)
			pw.WriteUint16(0x0A83) // Zone.exe: "You cannot rest near NPCs" / too close
			_ = client.SendPacket(pw)
			return
		}
	}

	// Resolver el Handle oficial de MiniHouse.shn del diseño activo en Box 12 slot 0
	// (Zone.exe sp_MakeTentBriefInfo @ 0x0056E78C lee MiniHouse->Handle: 0=House_MushRoom, 44=GoldCat, 494=WhiteCat01_P).
	tentID := h.resolveActiveMiniHouseHandle(player)
	if pkt.Reader.Remaining() >= 2 {
		if id, err := pkt.Reader.ReadUint16(); err == nil {
			tentID = id
		}
	}

	player.CurrentMap.PitchTent(player, tentID)

	pw := protocol.NewPacketWriter(protocol.PROTO_NC_ACT_PITCHTENT_ACK)
	pw.WriteUint16(0x0A81) // OK to rest
	_ = client.SendPacket(pw)
}

func (h *Handler) handleEndRest(client *network.Client, pkt *protocol.Packet) {
	player, ok := h.getPlayer(client)
	if !ok || player == nil || player.CurrentMap == nil {
		return
	}

	player.CurrentMap.FoldTent(player)

	pw := protocol.NewPacketWriter(protocol.PROTO_NC_ACT_FOLDTENT_ACK)
	pw.WriteUint16(0x0A81)
	_ = client.SendPacket(pw)
}

func (h *Handler) handleSeedReq(client *network.Client, pkt *protocol.Packet) {
	ack := protocol.NewPacketWriter(protocol.PROTO_NC_MISC_SEED_ACK)
	ack.WriteUint16(0)
	_ = client.SendPacket(ack)
}

func (h *Handler) handleHideExceptMeOn(client *network.Client, pkt *protocol.Packet) {
	player, ok := h.getPlayer(client)
	if !ok || player == nil || player.CurrentMap == nil {
		return
	}
	player.HideExceptMe = true
	surrounding := player.CurrentMap.grid.GetSurroundingPlayers(player.Char.XPos, player.Char.YPos)
	for _, other := range surrounding {
		if other.MapObjectID == player.MapObjectID {
			continue
		}
		delPkt := protocol.NewPacketWriter(protocol.PROTO_NC_BRIEFINFO_BRIEFINFODELETE_CMD)
		delPkt.WriteUint16(other.MapObjectID)
		_ = client.SendPacket(delPkt)
	}
}

func (h *Handler) handleHideExceptMeOff(client *network.Client, pkt *protocol.Packet) {
	player, ok := h.getPlayer(client)
	if !ok || player == nil || player.CurrentMap == nil {
		return
	}
	player.HideExceptMe = false
	surrounding := player.CurrentMap.grid.GetSurroundingPlayers(player.Char.XPos, player.Char.YPos)
	for _, other := range surrounding {
		if other.MapObjectID == player.MapObjectID || !CanSeeHiddenPlayer(player, other) {
			continue
		}
		spawnOther := protocol.NewPacketWriter(protocol.PROTO_NC_BRIEFINFO_LOGINCHARACTER_CMD)
		other.WriteCharacterDisplay(spawnOther)
		_ = client.SendPacket(spawnOther)
	}
}

func (h *Handler) handleBriefInfoInform(client *network.Client, pkt *protocol.Packet) {
	player, ok := h.getPlayer(client)
	if !ok || player == nil || player.CurrentMap == nil {
		return
	}
	if pkt.Reader.Remaining() < 6 {
		return
	}
	_, _ = pkt.Reader.ReadUint16() // myHnd
	_, _ = pkt.Reader.ReadUint16() // cmd
	targetHnd, err := pkt.Reader.ReadUint16()
	if err != nil {
		return
	}

	zMap := player.CurrentMap
	now := time.Now()
	zMap.mu.RLock()
	otherPlayer, isPlayer := zMap.players[targetHnd]
	mobObj, isMob := zMap.mobs[targetHnd]
	npcObj, isNPC := zMap.npcs[targetHnd]
	itemObj, isItem := zMap.droppedItems[targetHnd]
	tentID, isTent := zMap.tents[targetHnd]
	petObj, isPet := zMap.pets[targetHnd]
	doorObj, isDoor := zMap.doorsByHandle[targetHnd]
	moverObj, isMover := zMap.activeMovers[targetHnd]
	var mfObj *ActiveMagicField
	for _, mf := range zMap.magicFields {
		if mf != nil && mf.Handle == targetHnd && mf.Caster != nil && mf.SkillDef != nil && !now.After(mf.ExpiresAt) {
			mfObj = mf
			break
		}
	}
	zMap.mu.RUnlock()

	if isPlayer && otherPlayer != nil {
		callerIsGM := isZoneGM(player)
		if !player.HideExceptMe && (!otherPlayer.IsGMHidden || callerIsGM) && CanSeeHiddenPlayer(player, otherPlayer) {
			pw := protocol.NewPacketWriter(protocol.PROTO_NC_BRIEFINFO_LOGINCHARACTER_CMD)
			otherPlayer.WriteCharacterDisplay(pw)
			_ = client.SendPacket(pw)
		}
	} else if isMob && mobObj != nil && !mobObj.IsDead && !isMobInvisible(mobObj) {
		pw := protocol.NewPacketWriter(protocol.PROTO_NC_BRIEFINFO_REGENMOB_CMD)
		mobObj.WriteRegenMob(pw, 0)
		_ = client.SendPacket(pw)
	} else if isNPC && npcObj != nil {
		pw := protocol.NewPacketWriter(protocol.PROTO_NC_BRIEFINFO_MOB_CMD)
		pw.WriteByte(1)
		npcObj.WriteRegenMob(pw)
		_ = client.SendPacket(pw)
	} else if isItem && itemObj != nil {
		pw := protocol.NewPacketWriter(protocol.PROTO_NC_BRIEFINFO_DROPEDITEM_CMD)
		itemObj.WriteDropEntryForViewer(pw, player, now)
		_ = client.SendPacket(pw)
	} else if isPet && petObj != nil {
		pw := protocol.NewPacketWriter(protocol.PROTO_NC_BRIEFINFO_REGENPET_CMD)
		WriteRegenPet(pw, petObj)
		_ = client.SendPacket(pw)
	} else if isDoor && doorObj != nil {
		pw := protocol.NewPacketWriter(protocol.PROTO_NC_BRIEFINFO_BUILDDOOR_CMD)
		doorObj.WriteBuildDoor(pw)
		_ = client.SendPacket(pw)
	} else if isMover && moverObj != nil {
		pw := protocol.NewPacketWriter(protocol.PROTO_NC_BRIEFINFO_REGENMOVER_CMD)
		moverObj.WriteRegenMover(pw)
		_ = client.SendPacket(pw)
	} else if mfObj != nil {
		brief := ZoneMagicFieldBrief{
			Handle:  mfObj.Handle,
			Caster:  mfObj.Caster.MapObjectID,
			SkillID: mfObj.SkillDef.ID,
			X:       mfObj.X,
			Y:       mfObj.Y,
			Radius:  mfObj.Radius,
		}
		pw := protocol.NewPacketWriter(protocol.PROTO_NC_BRIEFINFO_MAGICFIELDSPREAD_CMD)
		brief.WriteMagicFieldSpread(pw)
		_ = client.SendPacket(pw)
	} else if isTent {
		pw := protocol.NewPacketWriter(protocol.PROTO_NC_ACT_SOMEONEPITCHTENT_CMD)
		pw.WriteUint16(targetHnd)
		pw.WriteUint16(tentID)
		pw.WriteUint32(0xFFFFFFFF)
		pw.WriteUint32(0xFFFFFFFF)
		pw.WriteUint16(0xFFFF)
		_ = client.SendPacket(pw)
	}
}

func (h *Handler) handleWingSave(client *network.Client, pkt *protocol.Packet) {
	player, ok := h.getPlayer(client)
	if !ok || player == nil || player.CurrentMap == nil || player.Char == nil {
		return
	}
	var where byte
	if pkt.Reader.Remaining() >= 1 {
		where, _ = pkt.Reader.ReadByte()
	}
	// sp_NC_MAP_WING_SAVE_REQ (0x00589C80): validar estado (bitmask 0x46) y permisos LinkIn/LinkOut/!SystemMap
	if player.State != 0 && player.State != 1 && player.State != 2 && player.State != 6 {
		h.sendUint16Ack(client, protocol.PROTO_NC_MAP_WING_SAVE_ACK, 0x1146)
		return
	}
	if !CanMapWingSave(player.CurrentMap) {
		h.sendUint16Ack(client, protocol.PROTO_NC_MAP_WING_SAVE_ACK, 0x1143)
		return
	}
	if player.SavedWingLocations == nil {
		player.SavedWingLocations = make(map[byte]WingLocation)
	}
	player.SavedWingLocations[where] = WingLocation{
		MapID: player.CurrentMap.EffectiveBaseMapID(),
		X:     player.Char.XPos,
		Y:     player.Char.YPos,
	}
	// so_SendErrorCode(dept=6, cmd=21, err=0) -> PROTO_NC_MAP_WING_SAVE_ACK (0x1815, wire len = 4)
	ack := protocol.NewPacketWriter(protocol.PROTO_NC_MAP_WING_SAVE_ACK)
	ack.WriteUint16(0) // success
	_ = client.SendPacket(ack)
}

func (h *Handler) handleToNormalCoord(client *network.Client, pkt *protocol.Packet) {
	player, ok := h.getPlayer(client)
	if !ok || player == nil || player.CurrentMap == nil || player.Char == nil {
		return
	}
	moved := false
	if player.CurrentMap.blockInfo != nil {
		tx, ty := blockinfo.WorldToTile(float64(player.Char.XPos), float64(player.Char.YPos))
		if player.CurrentMap.blockInfo.IsMoveBlocked(tx, ty) {
			if nx, ny, ok := player.CurrentMap.blockInfo.FindNearestWalkable(tx, ty, 50); ok {
				wx, wy := blockinfo.TileToWorld(nx, ny)
				player.Char.XPos = int(wx)
				player.Char.YPos = int(wy)
				moved = true
			}
		}
	}
	// sp_NC_MAP_TONORMALCOORD_CMD (0x005522A0): notificar la nueva coordenada válida con MOVEFAIL + syncMoveAOI
	if moved {
		player.ClearMovement()
		player.CurrentMap.sendMoveFail(player)
		player.CurrentMap.syncMoveAOI(player, player.Char.XPos, player.Char.YPos, nil)
	}
}

// handleGatherStart implementa sp_NC_ACT_GATHERSTART_REQ (re/XelZone.exe @ 0x0046CCB0)
// validando estado (bitmask 0x06), Gather.shn (sp_GatherCheck @ 0x0046AD70) y MobType recolectable
// (ShineMob::so_mob_CanGathered @ 0x0046AF50).
func (h *Handler) handleGatherStart(client *network.Client, pkt *protocol.Packet) {
	player, ok := h.getPlayer(client)
	if !ok || player == nil || player.CurrentMap == nil {
		return
	}
	var objHandle uint16
	if pkt.Reader.Remaining() >= 2 {
		if hnd, err := pkt.Reader.ReadUint16(); err == nil {
			objHandle = hnd
		}
	}
	sendGatherStartAck := func(picker, obj, errCode uint16) {
		ack := protocol.NewPacketWriter(protocol.PROTO_NC_ACT_GATHERSTART_ACK)
		ack.WriteUint16(picker)
		ack.WriteUint16(obj)
		ack.WriteUint16(errCode)
		_ = client.SendPacket(ack)
	}

	// sp_NC_ACT_GATHERSTART_REQ: validar estado del jugador (bitmask 0x06 = State 1 o 2) -> 0x0B04
	if player.State != 1 && player.State != 2 {
		sendGatherStartAck(0xFFFF, objHandle, ErrGatherInvalidState)
		return
	}
	// Validar que no esté ya recolectando ([esi+0x2a308] == 0xFFFF) -> 0x0B05
	if player.GatheringObj != 0 {
		sendGatherStartAck(0xFFFF, objHandle, ErrGatherAlreadyGathering)
		return
	}

	mob := player.CurrentMap.GetMonster(objHandle)
	if mob == nil || mob.IsDead {
		sendGatherStartAck(0xFFFF, objHandle, ErrGatherInvalidObject)
		return
	}

	// Construir verificador de herramientas en inventario/equipo del jugador (ItemBoxIterator en 0x0046AE38)
	var ownedItems map[uint16]bool
	hasItemFn := func(itemID uint16) bool {
		if h.charRepo == nil || player.Char == nil {
			return false
		}
		if ownedItems == nil {
			ownedItems = make(map[uint16]bool)
			if items, err := h.charRepo.GetCharacterItems(player.Char.ID); err == nil {
				for _, it := range items {
					if it != nil && (it.StorageType == 9 || it.StorageType == 8) && it.ItemID > 0 && it.ItemID != 0xFFFF {
						ownedItems[it.ItemID] = true
					}
				}
			}
		}
		return ownedItems[itemID]
	}

	var pickerID uint16 = 0xFFFF
	var errCode uint16 = ErrGatherInvalidObject
	if h.dataStore != nil && h.dataStore.GatherCatalog != nil && len(h.dataStore.GatherCatalog.Entries) > 0 {
		pickerID, errCode = h.dataStore.GatherCatalog.CanGather(mob.MobType, hasItemFn)
	} else {
		// Fallback mínimo si Gather.shn no está cargado en un test unitario aislado
		if gType, okType := GatherTypeForMobType(mob.MobType); okType {
			if gType == GatherTypeMining {
				errCode = ErrGatherNoTool
			} else {
				errCode = ErrGatherSuccess
			}
		}
	}

	// PROTO_NC_ACT_GATHERSTART_ACK (6 bytes: picker uint16, object uint16, err uint16)
	sendGatherStartAck(pickerID, objHandle, errCode)
	if errCode != ErrGatherSuccess {
		return
	}

	player.GatheringObj = objHandle
	maxSec := uint16(15)
	if h.dataStore != nil {
		if v, okSD := h.dataStore.GetSingleData("Gather_MaxTime_Gatherable"); okSD && v > 0 {
			maxSec = v
		}
	}
	player.GatheringExpireAt = time.Now().Add(time.Duration(maxSec) * time.Second)

	// PROTO_NC_ACT_SOMEONEGATHERSTART_CMD (6 bytes: player uint16, object uint16, picker uint16)
	pw := protocol.NewPacketWriter(protocol.PROTO_NC_ACT_SOMEONEGATHERSTART_CMD)
	pw.WriteUint16(player.MapObjectID)
	pw.WriteUint16(objHandle)
	pw.WriteUint16(pickerID)
	player.CurrentMap.grid.BroadcastAOI(pw, player.Char.XPos, player.Char.YPos, player.MapObjectID)
}

func (h *Handler) handleGatherCancel(client *network.Client, pkt *protocol.Packet) {
	player, ok := h.getPlayer(client)
	if !ok || player == nil || player.CurrentMap == nil {
		return
	}
	h.cancelPlayerGather(player)
}

// cancelPlayerGather cancela una recolección en curso y difunde PROTO_NC_ACT_SOMEONEGATHERCANCEL_CMD (0x2031).
func (h *Handler) cancelPlayerGather(player *ZonePlayer) {
	if player == nil || player.CurrentMap == nil {
		return
	}
	objHandle := player.GatheringObj
	player.GatheringObj = 0
	player.GatheringExpireAt = time.Time{}
	if objHandle == 0 {
		return
	}

	// PROTO_NC_ACT_SOMEONEGATHERCANCEL_CMD (4 bytes: player uint16, object uint16)
	pw := protocol.NewPacketWriter(protocol.PROTO_NC_ACT_SOMEONEGATHERCANCEL_CMD)
	pw.WriteUint16(player.MapObjectID)
	pw.WriteUint16(objHandle)
	player.CurrentMap.grid.BroadcastAOI(pw, player.Char.XPos, player.Char.YPos, 0)
}

// handleGatherComplete implementa sp_NC_ACT_GATHERCOMPLETE_REQ / sp_GatherComplete (re/XelZone.exe @ 0x0046B2F0).
func (h *Handler) handleGatherComplete(client *network.Client, pkt *protocol.Packet) {
	player, ok := h.getPlayer(client)
	if !ok || player == nil || player.CurrentMap == nil {
		return
	}
	sendGatherCompleteAck := func(errCode, obj uint16) {
		ack := protocol.NewPacketWriter(protocol.PROTO_NC_ACT_GATHERCOMPLETE_ACK)
		ack.WriteUint16(errCode)
		ack.WriteUint16(obj)
		_ = client.SendPacket(ack)
	}

	// sp_GatherComplete: validar estado bitmask 0x06 -> 0x0B04
	if player.State != 1 && player.State != 2 {
		sendGatherCompleteAck(ErrGatherInvalidState, player.GatheringObj)
		return
	}
	objHandle := player.GatheringObj
	if objHandle == 0 {
		sendGatherCompleteAck(ErrGatherNotGathering, 0)
		return
	}
	player.GatheringObj = 0
	player.GatheringExpireAt = time.Time{}

	mob := player.CurrentMap.GetMonster(objHandle)
	if mob == nil || mob.IsDead {
		sendGatherCompleteAck(ErrGatherInvalidObject, objHandle)
		return
	}
	if _, gatherable := GatherTypeForMobType(mob.MobType); !gatherable {
		sendGatherCompleteAck(ErrGatherInvalidObject, objHandle)
		return
	}

	// PROTO_NC_ACT_GATHERCOMPLETE_ACK (4 bytes: err uint16 = 0x0B01, object uint16)
	sendGatherCompleteAck(ErrGatherSuccess, objHandle)

	// PROTO_NC_ACT_SOMEONEGATHERCOMPLETE_CMD (4 bytes: player uint16, object uint16)
	pw := protocol.NewPacketWriter(protocol.PROTO_NC_ACT_SOMEONEGATHERCOMPLETE_CMD)
	pw.WriteUint16(player.MapObjectID)
	pw.WriteUint16(objHandle)
	player.CurrentMap.grid.BroadcastAOI(pw, player.Char.XPos, player.Char.YPos, player.MapObjectID)

	mob.mu.Lock()
	mob.CurHP = 0
	mob.IsDead = true
	mob.mu.Unlock()

	// NotifyMonsterDeath agenda el 0x1C0E (BRIEFINFODELETE) tras 3s para respetar la animación de gather/muerte
	player.CurrentMap.NotifyMonsterDeath(mob, player)

	// sp_PetSystem_ChangeTendency(5) en re/XelZone.exe @ 0x0046B5D5
	if player.ActivePet != nil {
		h.FeedActivePet(player, 1, 0)
	}
}

func (h *Handler) handleRideFeeding(client *network.Client, pkt *protocol.Packet) {
	player, ok := h.getPlayer(client)
	if !ok || player == nil || player.Char == nil {
		return
	}
	ack := protocol.NewPacketWriter(protocol.PROTO_NC_ACT_RIDE_FEEDING_ACK)
	if pkt.Reader.Remaining() >= 1 && h.charRepo != nil {
		slot, err := pkt.Reader.ReadByte()
		if err == nil {
			if foodIt := h.findItemAt(player.Char.ID, 9, int16(slot)); foodIt != nil {
				var feedAmt uint16 = 2500
				if h.itemStore != nil {
					if info, ok := h.itemStore.GetItemInfo(foodIt.ItemID); ok && info != nil {
						if info.Class != 22 {
							ack.WriteUint16(1) // no es comida de montura
							_ = client.SendPacket(ack)
							return
						}
						if eff, hasEff := h.itemStore.GetItemUseEffect(info.InxName); hasEff && eff != nil && eff.UseValueA > 0 {
							feedAmt = eff.UseValueA
						}
					}
				}
				if _, fed := h.feedPlayerMover(player, feedAmt); fed {
					h.consumeItemUnits(player, foodIt, 1)
				}
			}
		}
	}
	ack.WriteUint16(0) // success
	_ = client.SendPacket(ack)
}

func (h *Handler) sendMoverFail(client *network.Client, opCode uint16, errCode uint16) {
	fail := protocol.NewPacketWriter(opCode)
	fail.WriteUint16(errCode)
	_ = client.SendPacket(fail)
}

func (h *Handler) handleMoverRideOn(client *network.Client, pkt *protocol.Packet) {
	player, ok := h.getPlayer(client)
	if !ok || player == nil || player.CurrentMap == nil {
		return
	}
	// FieldAttr.Permissions.CanRide (54 mapas restringidos: dungeons, Abyss, bosses)
	if !CanMapRide(player.CurrentMap) {
		h.sendMoverFail(client, protocol.PROTO_NC_MOVER_RIDE_ON_FAIL_CMD, 0x306A)
		return
	}
	// sp_NC_MOVER_RIDE_ON_REQ (Zone.exe 0x00563300): bitmask de estado 0x06 (Normal=1, Move=2) -> 0x306A
	if (player.State != 0 && player.State != 1 && player.State != 2) || player.MoverHandle != 0 {
		h.sendMoverFail(client, protocol.PROTO_NC_MOVER_RIDE_ON_FAIL_CMD, 0x306A)
		return
	}
	var moverHnd uint16 = 1
	var slot uint8 = 0
	if pkt.Reader.Remaining() >= 3 {
		if hnd, err := pkt.Reader.ReadUint16(); err == nil {
			moverHnd = hnd
		}
		if s, err := pkt.Reader.ReadByte(); err == nil {
			slot = s
		}
		// som_GetObject == NULL (Zone.exe 0x0056336a): 0x306B
		if moverHnd == 0 {
			h.sendMoverFail(client, protocol.PROTO_NC_MOVER_RIDE_ON_FAIL_CMD, 0x306B)
			return
		}
	}

	var runSpd uint16 = 220
	var walkSpd uint16 = 110
	var mvGrade uint8 = 0
	if mv := player.CurrentMap.GetMover(moverHnd); mv != nil {
		mvGrade = mv.Grade
		if def, ok := h.lookupMoverDefByID(mv.ID); ok && def != nil {
			if slot >= def.MaxCharSlot {
				h.sendMoverFail(client, protocol.PROTO_NC_MOVER_RIDE_ON_FAIL_CMD, 0x306C)
				return
			}
			runSpd = moverRunSpeedScale(def.RunSpeed)
			walkSpd = moverWalkSpeedScale(def.WalkSpeed)
		}
		if int(slot) < len(mv.SlotHandle) {
			if mv.SlotHandle[slot] != 0 && mv.SlotHandle[slot] != player.MapObjectID {
				h.sendMoverFail(client, protocol.PROTO_NC_MOVER_RIDE_ON_FAIL_CMD, 0x306C)
				return
			}
			mv.SlotHandle[slot] = player.MapObjectID
		}
	}

	player.MoverHandle = moverHnd
	player.MoverSlot = slot
	player.MoverSpeed = runSpd
	player.State = 6 // Mount

	ack := protocol.NewPacketWriter(protocol.PROTO_NC_MOVER_RIDE_ON_CMD)
	ack.WriteUint16(moverHnd)
	ack.WriteByte(slot)
	ack.WriteByte(mvGrade)
	_ = client.SendPacket(ack)

	someonePw := protocol.NewPacketWriter(protocol.PROTO_NC_MOVER_SOMEONE_RIDE_ON_CMD)
	someonePw.WriteUint16(player.MapObjectID)
	someonePw.WriteUint16(moverHnd)
	someonePw.WriteByte(slot)
	someonePw.WriteByte(mvGrade)
	player.CurrentMap.grid.BroadcastAOI(someonePw, player.Char.XPos, player.Char.YPos, player.MapObjectID)

	// PROTO_NC_MOVER_MOVESPEED_CMD (0xCC0D, 6B): nMoverHandle(2) + nWalk(2) + nRun(2)
	spdPw := protocol.NewPacketWriter(protocol.PROTO_NC_MOVER_MOVESPEED_CMD)
	spdPw.WriteUint16(moverHnd)
	spdPw.WriteUint16(walkSpd)
	spdPw.WriteUint16(player.MoverSpeed)
	player.CurrentMap.grid.BroadcastAOI(spdPw, player.Char.XPos, player.Char.YPos, 0)

	if h.gameLogDispatcher != nil && player.Char != nil {
		h.gameLogDispatcher.EnqueueTypeG(1, player.Char.ID, player.CurrentMap.MapID, player.Char.XPos, player.Char.YPos, 0, int(moverHnd), int64(moverHnd), 1, int(slot), 0)
	}
}

func (h *Handler) handleMoverRideOff(client *network.Client, pkt *protocol.Packet) {
	player, ok := h.getPlayer(client)
	if !ok || player == nil || player.CurrentMap == nil {
		return
	}
	// sp_NC_MOVER_RIDE_OFF_REQ (Zone.exe 0x00563498): exige player.State == 6 (Mounted) -> 0x3081
	if player.State != 6 || player.MoverHandle == 0 {
		h.sendMoverFail(client, protocol.PROTO_NC_MOVER_RIDE_OFF_FAIL_CMD, 0x3081)
		return
	}
	oldHnd := player.MoverHandle
	h.dismountPlayerMover(client, player)

	if h.gameLogDispatcher != nil && player.Char != nil {
		h.gameLogDispatcher.EnqueueTypeG(2, player.Char.ID, player.CurrentMap.MapID, player.Char.XPos, player.Char.YPos, 0, int(oldHnd), int64(oldHnd), 0, 0, 0)
	}
}

// SetAccountRepo configura el repositorio de cuentas y logs oficial (tLogout, tReport, etc.).
// SetItemStore sets the item data store for equipment and attribute serialization.
func (h *Handler) SetItemStore(store *item.Store) {
	h.mu.Lock()
	defer h.mu.Unlock()
	h.itemStore = store
}

func (h *Handler) SetAccountRepo(repo *database.MySQLAccountRepository) {
	h.mu.Lock()
	defer h.mu.Unlock()
	h.accountRepo = repo
	if repo != nil {
		h.accountShopRepo = repo
	} else {
		h.accountShopRepo = nil
	}
}

// SetAccountShopRepo configura la interfaz de tienda/charged inventory (para Account DB o mocks de test).
func (h *Handler) SetAccountShopRepo(repo database.AccountShopRepository) {
	h.mu.Lock()
	defer h.mu.Unlock()
	h.accountShopRepo = repo
}

func (h *Handler) getChargedShopRepo() database.AccountShopRepository {
	if h.accountShopRepo != nil {
		return h.accountShopRepo
	}
	if h.accountRepo != nil {
		return h.accountRepo
	}
	return nil
}

// ActivePlayersCount retorna la cantidad actual de jugadores conectados en la zona.
func (h *Handler) ActivePlayersCount() int {
	h.mu.RLock()
	defer h.mu.RUnlock()
	return len(h.players)
}

// ActivePlayersSnapshot retorna una instantánea de los jugadores para telemetría de clases.
func (h *Handler) ActivePlayersSnapshot() []*ZonePlayer {
	h.mu.RLock()
	defer h.mu.RUnlock()
	list := make([]*ZonePlayer, 0, len(h.players))
	for _, p := range h.players {
		if p != nil {
			list = append(list, p)
		}
	}
	return list
}

// handleRewardInvenOpen implementa sp_NC_ITEM_REWARDINVENOPEN_REQ (0x302C) y so_ply_FillRewardInven (0x302D)
// según Zone.pdb (RewardInven.cpp, RVA 0xFB060 y 0xFB310):
//   - Lee uint16 page (24 slots por página: from = page * 24, to = page * 24 + 23)
//   - Consulta tItem con nStorageType = 2 (Reward Inventory)
//   - Responde con 0x302D (PROTO_NC_ITEM_REWARDINVENOPEN_ACK): itemcounter (1B) + PROTO_ITEMPACKET_INFORM[itemcounter]
func (h *Handler) handleRewardInvenOpen(client *network.Client, pkt *protocol.Packet) {
	player, ok := h.getPlayer(client)
	if !ok || player == nil || player.Char == nil {
		return
	}

	// sp_NC_ITEM_REWARDINVENOPEN_REQ (0x004FC0D7..0x004FC11D): bitmask 0x56 -> 0x302E con 0x1203
	if !checkItemStateMask(player, 0x56) || player.ActiveTrade != nil || player.ActiveBooth != nil {
		fail := protocol.NewPacketWriter(protocol.PROTO_NC_ITEM_REWARDINVENOPENFAIL_ACK)
		fail.WriteUint16(0x1203)
		_ = client.SendPacket(fail)
		return
	}

	page, err := pkt.Reader.ReadUint16()
	if err != nil {
		page = 0
	}
	fromSlot := int16(page * 24)
	toSlot := int16(page*24 + 23)

	var pageItems []*database.Item
	if h.charRepo != nil {
		allRewardItems, err := h.charRepo.GetItemsByStorage(player.Char.ID, 2) // nStorageType = 2 (Reward Storage en Zone.exe)
		if err == nil {
			for _, it := range allRewardItems {
				if it != nil && it.Storage >= fromSlot && it.Storage <= toSlot {
					pageItems = append(pageItems, it)
				}
			}
		}
	}

	ack := protocol.NewPacketWriter(protocol.PROTO_NC_ITEM_REWARDINVENOPEN_ACK)
	ack.WriteByte(byte(len(pageItems))) // itemcounter (1 byte)
	for _, it := range pageItems {
		loc := (uint16(2) << 10) | (uint16(it.Storage) & 0x03FF)
		attrBuf := h.buildItemAttrFromDB(it)
		dataSize := byte(2 + 2 + len(attrBuf))
		ack.WriteByte(dataSize)    // datasize
		ack.WriteUint16(loc)       // location: ITEM_INVEN (box=2)
		ack.WriteUint16(it.ItemID) // ItemID
		ack.WriteBytes(attrBuf)    // attr (iac_fill2buffer)
	}
	_ = client.SendPacket(ack)
}

// resolveChargedGoodsBundle resuelve un GoodsNo de tChargeItem usando ItemShop.shn (ItemMall::im_FindStruct).
// sp_NC_ITEM_CHARGED_WITHDRAW_REQ (0x004928E5): límite < 32 ítems por paquete.
func (h *Handler) resolveChargedGoodsBundle(ci *database.ChargedItem) []struct {
	itemID uint16
	lot    uint32
} {
	type bundleEntry struct {
		itemID uint16
		lot    uint32
	}
	var rawEntries []bundleEntry
	if h.itemStore == nil || ci == nil {
		return nil
	}
	if tbl := h.getSHN("ItemShop"); tbl != nil {
		for _, row := range tbl.Rows {
			if row.GetUint32("goodsNo") == ci.GoodsNo {
				inxName := strings.TrimSpace(row.GetString("InxName"))
				lot := row.GetUint32("Lot")
				if lot == 0 {
					lot = 1
				}
				if info, ok := h.itemStore.GetItemInfoByName(inxName); ok && info != nil {
					rawEntries = append(rawEntries, bundleEntry{itemID: info.ID, lot: lot})
					if len(rawEntries) >= 31 { // < 32 en 0x004928E5
						break
					}
				}
			}
		}
	}
	out := make([]struct {
		itemID uint16
		lot    uint32
	}, len(rawEntries))
	for i, e := range rawEntries {
		out[i].itemID = e.itemID
		out[i].lot = e.lot
	}
	return out
}

// findFreeInvenSlots encuentra hasta `needed` slots libres distintos en Box 9 (Inventory).
func (h *Handler) findFreeInvenSlots(charID int, needed int) ([]int16, bool) {
	if h.charRepo == nil || needed <= 0 {
		return nil, false
	}
	items, err := h.charRepo.GetCharacterItems(charID)
	if err != nil {
		return nil, false
	}
	used := make(map[int16]bool)
	for _, it := range items {
		if it != nil && it.StorageType == 9 {
			used[it.Storage] = true
		}
	}
	maxSlots := h.charBagMaxSlots(charID, 9)
	slots := make([]int16, 0, needed)
	for s := int16(0); s < maxSlots && len(slots) < needed; s++ {
		if !used[s] {
			slots = append(slots, s)
			used[s] = true
		}
	}
	return slots, len(slots) == needed
}

// handleChargedInvenOpen implementa sp_NC_ITEM_CHARGEDINVENOPEN_REQ (0x3020, VA 0x004923C0) y so_ply_FillChargedInven (0x3021):
func (h *Handler) handleChargedInvenOpen(client *network.Client, pkt *protocol.Packet) {
	player, ok := h.getPlayer(client)
	if !ok || player == nil || player.Char == nil {
		return
	}

	// 0x00492437..0x00492472: bitmask 0x5E -> 0x3021 con 0x1042
	if !checkItemStateMask(player, 0x5E) || player.ActiveTrade != nil || player.ActiveBooth != nil {
		ack := protocol.NewPacketWriter(protocol.PROTO_NC_ITEM_CHARGEDINVENOPEN_ACK)
		ack.WriteUint16(0x1042)
		_ = client.SendPacket(ack)
		return
	}

	page, err := pkt.Reader.ReadUint16()
	if err != nil {
		page = 0
	}
	player.ChargedInvenOpened = true

	var pageItems []*database.ChargedItem
	if shopRepo := h.getChargedShopRepo(); shopRepo != nil {
		allCharged, err := shopRepo.GetChargedItems(player.Char.AccountID)
		if err == nil && len(allCharged) > 0 {
			startIdx := int(page) * 24
			endIdx := startIdx + 24
			if startIdx < len(allCharged) {
				if endIdx > len(allCharged) {
					endIdx = len(allCharged)
				}
				pageItems = allCharged[startIdx:endIdx]
			}
		}
	}

	ack := protocol.NewPacketWriter(protocol.PROTO_NC_ITEM_CHARGEDINVENOPEN_ACK)
	ack.WriteUint16(0x1041)
	ack.WriteByte(3)
	ack.WriteUint16(uint16(len(pageItems)))
	for _, ci := range pageItems {
		ack.WriteUint32(ci.RowNo)
		ack.WriteUint32(ci.GoodsNo)
		ack.WriteUint32(ci.Amount)
		ack.WriteUint32(database.PackShineDateTime(ci.RegisterDate))
	}
	_ = client.SendPacket(ack)
}

// handleChargedWithdraw implementa sp_NC_ITEM_CHARGED_WITHDRAW_REQ (0x3022, VA 0x00492660) y so_ply_ChargedWithdraw (0x3023):
func (h *Handler) handleChargedWithdraw(client *network.Client, pkt *protocol.Packet) {
	player, ok := h.getPlayer(client)
	if !ok || player == nil || player.Char == nil {
		return
	}

	itemOrderNo, err := pkt.Reader.ReadUint32()
	if err != nil {
		return
	}

	sendWithdrawAck := func(errCode uint16) {
		ack := protocol.NewPacketWriter(protocol.PROTO_NC_ITEM_CHARGED_WITHDRAW_ACK)
		ack.WriteUint32(itemOrderNo)
		ack.WriteUint16(errCode)
		_ = client.SendPacket(ack)
	}

	// 0x00492704: bitmask 0x5E -> 0x1042
	if !checkItemStateMask(player, 0x5E) || player.ActiveTrade != nil || player.ActiveBooth != nil {
		sendWithdrawAck(0x1042)
		return
	}
	// 0x00492751: mapa nulo -> 0x1046
	if player.CurrentMap == nil {
		sendWithdrawAck(0x1046)
		return
	}
	if !player.ChargedInvenOpened {
		sendWithdrawAck(0x1043)
		return
	}
	// 0x0049285D: withdraw en curso -> 0x104B
	if player.ChargedWithdrawPending {
		sendWithdrawAck(0x104B)
		return
	}
	player.ChargedWithdrawPending = true
	defer func() { player.ChargedWithdrawPending = false }()

	shopRepo := h.getChargedShopRepo()
	if shopRepo == nil || h.charRepo == nil {
		sendWithdrawAck(0x1044)
		return
	}

	chargedList, err := shopRepo.GetChargedItems(player.Char.AccountID)
	if err != nil {
		sendWithdrawAck(0x1044)
		return
	}
	var target *database.ChargedItem
	for _, ci := range chargedList {
		if ci != nil && ci.RowNo == itemOrderNo {
			target = ci
			break
		}
	}
	if target == nil {
		sendWithdrawAck(0x1044)
		return
	}

	bundle := h.resolveChargedGoodsBundle(target)
	if len(bundle) == 0 {
		sendWithdrawAck(0x1044) // 0x004927E9: ItemMall::im_FindStruct nulo -> 0x1044
		return
	}
	if len(bundle) >= 32 {
		sendWithdrawAck(0x1047) // 0x004928E5
		return
	}

	freeSlots, hasSlots := h.findFreeInvenSlots(player.Char.ID, len(bundle))
	if !hasSlots {
		sendWithdrawAck(0x1045)
		return
	}

	if err := shopRepo.DrawChargedItemForUser(int64(itemOrderNo), player.Char.AccountID); err != nil {
		log.Printf("[Zone][%s] DrawChargedItemForUser %d (user %d) failed: %v",
			client.RemoteAddr(), itemOrderNo, player.Char.AccountID, err)
		sendWithdrawAck(0x1044)
		return
	}

	for i, entry := range bundle {
		newIt := &database.Item{
			StorageType: 9,
			Owner:       player.Char.ID,
			Storage:     freeSlots[i],
			ItemID:      entry.itemID,
			Flags:       int32(entry.lot),
		}
		if err := h.charRepo.CreateItem(newIt); err != nil {
			log.Printf("[Zone][%s] ChargedWithdraw CreateItem (order=%d item=%d) failed: %v",
				client.RemoteAddr(), itemOrderNo, entry.itemID, err)
			sendWithdrawAck(0x1047)
			return
		}
		// Inicializar atributos temporales/durabilidad/cantidad por defecto (incluye Class 0x18/0x17/0x0A/0x1A/0x25)
		h.initItemDefaultOptions(newIt)
		h.sendCellChangeFull(client, 9, freeSlots[i], newIt, 0xFFFF)
		if h.gameLogDispatcher != nil && player.CurrentMap != nil {
			h.gameLogDispatcher.EnqueueType6(1, player.Char.ID, player.CurrentMap.MapID, player.Char.XPos, player.Char.YPos, 0, int(newIt.ItemID), newIt.ItemKey)
		}
	}

	sendWithdrawAck(0x1041)
}

// SetWorldID asigna el worldNo para auditoría oficial y telemetría.
func (h *Handler) SetWorldID(id byte) {
	h.mu.Lock()
	defer h.mu.Unlock()
	h.worldID = id
}

// SetZoneNo asigna el zoneNo de la instancia para enrutamiento y saltos inter-zona.
func (h *Handler) SetZoneNo(zoneNo uint16) {
	h.mu.Lock()
	defer h.mu.Unlock()
	h.zoneNo = zoneNo
}

// SetDataStore sets the entire loaded game data store for the zone handler.
func (h *Handler) SetDataStore(ds *DataStore) {
	h.mu.Lock()
	defer h.mu.Unlock()
	h.dataStore = ds
	if ds != nil {
		if ds.ClassStore != nil {
			h.classStore = ds.ClassStore
		}
		if ds.FieldStore != nil {
			h.fieldStore = ds.FieldStore
		}
		if ds.ItemStore != nil {
			h.itemStore = ds.ItemStore
		}
		if ds.ChkEngine != nil {
			h.chkEngine = ds.ChkEngine
		}
		if ds.NPCStore != nil {
			h.npcStore = ds.NPCStore
		}
		if ds.MobInfoSHN != nil {
			h.mobInfoSHN = ds.MobInfoSHN
		}
		h.mapManager.SetNPCStore(ds.NPCStore, ds.MobInfoSHN)
		if ds.BlockInfo != nil {
			h.mapManager.SetBlockStore(ds.BlockInfo)
		}
		h.mapManager.SetDataStore(ds)
	}
}

// handleUseGate procesa 0x2070 (PROTO_NC_ACT_AUTO_WAY_FINDING_USE_GATE_REQ -> sp_NC_ACT_AUTO_WAY_FINDING_USE_GATE_REQ en Zone.pdb).
func (h *Handler) handleUseGate(client *network.Client, pkt *protocol.Packet) {
	player, ok := h.getPlayer(client)
	if !ok || player == nil || player.CurrentMap == nil {
		return
	}

	// Buscar el gate más cercano (sp_NC_ACT_AUTO_WAY_FINDING_USE_GATE_REQ valida Gate cercano; si falla -> nError = 0x2403)
	gate, found := player.CurrentMap.FindGateNear(player.Char.XPos, player.Char.YPos, 350.0)
	gateArg := gate.GateLinkArg()
	if !found || gate == nil || gateArg == "" {
		ack := protocol.NewPacketWriter(protocol.PROTO_NC_ACT_AUTO_WAY_FINDING_USE_GATE_ACK)
		ack.WriteUint16(0x2403)
		_ = client.SendPacket(ack)
		return
	}

	// PROTO_NC_ACT_AUTO_WAY_FINDING_USE_GATE_ACK (0x2071, wire len = 4, nError: 0)
	ack := protocol.NewPacketWriter(protocol.PROTO_NC_ACT_AUTO_WAY_FINDING_USE_GATE_ACK)
	ack.WriteUint16(0) // OK
	_ = client.SendPacket(ack)

	h.triggerGateWarp(player, gateArg)
}

// triggerGateWarp consulta LinkTable.json y ejecuta la teletransportación oficial entre mapas.
func (h *Handler) triggerGateWarp(player *ZonePlayer, gateArg string) {
	if player == nil || player.Client == nil || h.dataStore == nil || h.dataStore.NPCStore == nil {
		return
	}

	if time.Since(player.LastWarpTime) < 3*time.Second {
		return
	}

	link, found := h.dataStore.NPCStore.GetLinkByArg(gateArg)
	if !found {
		log.Printf("[Zone][%s] Gate '%s' not found in LinkTable", player.Client.RemoteAddr(), gateArg)
		return
	}
	// LinkTable.json: party == 0 prohíbe entrada en party (ej. AdlFHGate00)
	if link.Party == 0 && !isZoneGM(player) && h.charRepo != nil && player.Char != nil {
		if partyNo, _, _, err := h.charRepo.GetPartyByChar(player.Char.ID); err == nil && partyNo > 0 {
			log.Printf("[Zone][%s] Gate '%s' rejected: party entry disallowed (party=%d)", player.Client.RemoteAddr(), gateArg, partyNo)
			return
		}
	}

	log.Printf("[Zone][%s] Gate '%s' activated -> Warping to %s (%d, %d, Dir: %d)",
		player.Client.RemoteAddr(), gateArg, link.MapServer, link.X, link.Y, link.Direct)

	h.WarpPlayer(player, link.MapServer, int(link.X), int(link.Y), byte(link.Direct))
}

func isZoneGM(p *ZonePlayer) bool {
	if p == nil {
		return false
	}
	if p.Char != nil {
		return p.Char.AdminLevel > 0
	}
	// Fallback solo si el jugador aún no tiene Char cargado (1 = Player normal, >1 = cuenta GM/Admin).
	return p.Client != nil && p.Client.Admin > 1
}

// canEnterField valida existencia del mapa en FieldList, flags Teleport.LinkIn y requisitos en FieldLvCondition.shn.
func (h *Handler) canEnterField(player *ZonePlayer, targetMapID string) (bool, *field.FieldEntry) {
	if targetMapID == "" {
		return false, nil
	}
	isAdmin := isZoneGM(player)
	var f *field.FieldEntry
	if h.fieldStore != nil {
		entry, ok := h.fieldStore.GetField(targetMapID)
		if (!ok || entry == nil) && h.mapManager != nil {
			if inst := h.mapManager.GetMap(targetMapID); inst != nil && inst.FieldEntry != nil {
				entry = inst.FieldEntry
				ok = true
			}
		}
		if !ok || entry == nil {
			return false, nil
		}
		f = entry
		if !isAdmin && !f.Teleport.LinkIn && !f.IsKQ {
			return false, f
		}
	}
	if !isAdmin && player != nil && player.Char != nil && player.Char.Level > 0 {
		if tbl := h.getSHN("FieldLvCondition"); tbl != nil {
			for i := range tbl.Rows {
				row := &tbl.Rows[i]
				if !strings.EqualFold(strings.TrimSpace(row.GetString("MapIndex")), targetMapID) {
					continue
				}
				mode := row.GetByte("ModeIDLv")
				if mode > 1 {
					continue
				}
				lvFrom := row.GetUint16("LvFrom")
				lvTo := row.GetUint16("LvTo")
				charLv := uint16(player.Char.Level)
				if (lvFrom > 0 && charLv < lvFrom) || (lvTo > 0 && charLv > lvTo) {
					return false, f
				}
			}
		}
	}
	return true, f
}

func (h *Handler) sendUint16Ack(client *network.Client, opCode uint16, errCode uint16) {
	ack := protocol.NewPacketWriter(opCode)
	ack.WriteUint16(errCode)
	_ = client.SendPacket(ack)
}

// resolveClientMapID busca mapName en MapInfo.shn (columna MapName, case-insensitive)
// y devuelve su columna ID (uint16), que es el índice esperado por Fiesta.bin en
// LINKSAME (0x1809), LINKOTHER (0x180A) y REVIVESAME (0x104F).
// Verificado en Fiesta.bin: MapInfoTab::vfunc_1 (0x4615a0) + MapInfoTab::vfunc_3 (0x6a1110)
// indexan table->field_0xc4[ID] usando la columna uint16 ID (p. ej. RouN=150, Apoline=181, LegelVal=254),
// y LinkFrameWork (0x624b40) consulta directamente g_MapViewInfoTab->field_0xc4[mapID].
// Si MapInfo.shn no está cargado o no contiene el mapa, devuelve fallbackSerial.
func (h *Handler) resolveClientMapID(mapName string, fallbackSerial uint16) uint16 {
	mapName = strings.TrimSpace(mapName)
	if mapName == "" {
		return fallbackSerial
	}
	if h.dataStore != nil && h.dataStore.MapInfoCatalog != nil {
		if entry, ok := h.dataStore.MapInfoCatalog.GetByName(mapName); ok {
			return entry.ID
		}
		if h.mapManager != nil {
			if inst := h.mapManager.GetMap(mapName); inst != nil {
				if baseName := strings.TrimSpace(inst.EffectiveBaseMapID()); baseName != "" {
					if entry, ok := h.dataStore.MapInfoCatalog.GetByName(baseName); ok {
						return entry.ID
					}
				}
			}
		}
	}
	if tbl := h.getSHN("MapInfo"); tbl != nil {
		for i := range tbl.Rows {
			row := &tbl.Rows[i]
			if strings.EqualFold(strings.TrimSpace(row.GetString("MapName")), mapName) {
				return uint16(row.GetInt("ID"))
			}
		}
		if h.mapManager != nil {
			if inst := h.mapManager.GetMap(mapName); inst != nil && inst.FieldEntry != nil && inst.FieldEntry.MapID != "" {
				baseName := strings.TrimSpace(inst.FieldEntry.MapID)
				for i := range tbl.Rows {
					row := &tbl.Rows[i]
					if strings.EqualFold(strings.TrimSpace(row.GetString("MapName")), baseName) {
						return uint16(row.GetInt("ID"))
					}
				}
			}
		}
	}
	return fallbackSerial
}

// WarpPlayer traslada al jugador entre mapas oficiales, actualizando mapas, coordenadas y persistencia.
// Si el mapa pertenece a otra zona según FieldList (fiesta != h.zoneNo), realiza un traspaso inter-zona
// invocando usp_Session_IssueZoneTransfer y enviando PROTO_NC_CHAR_LOGIN_ACK.
// Devuelve true si el warp se ejecutó (mismo nodo o inter-zona), false si fue rechazado.
func (h *Handler) WarpPlayer(player *ZonePlayer, targetMapID string, x, y int, rotation byte) bool {
	return h.warpPlayerInternal(player, targetMapID, x, y, rotation, false)
}

func (h *Handler) WarpPlayerForce(player *ZonePlayer, targetMapID string, x, y int, rotation byte) bool {
	return h.warpPlayerInternal(player, targetMapID, x, y, rotation, true)
}

func (h *Handler) warpPlayerInternal(player *ZonePlayer, targetMapID string, x, y int, rotation byte, force bool) bool {
	if player == nil || player.Client == nil {
		return false
	}
	h.CleanupPlayerCasinoOnWarp(player)
	// Recordar mapa previo al entrar a una sala de Casino (GBHouse / Gamble) para PROTO_NC_GAMBLE_GAMBLEHOUSE_EXIT_REQ (0xBC02)
	if player.CurrentMap != nil && targetMapID != "" && !strings.EqualFold(player.CurrentMap.MapID, targetMapID) {
		lowTarget := strings.ToLower(targetMapID)
		lowCur := strings.ToLower(player.CurrentMap.MapID)
		if (strings.Contains(lowTarget, "gamble") || strings.Contains(lowTarget, "casino") || strings.HasPrefix(lowTarget, "gb")) &&
			!(strings.Contains(lowCur, "gamble") || strings.Contains(lowCur, "casino") || strings.HasPrefix(lowCur, "gb")) {
			px, py := player.GetPosition()
			player.CasinoPrevMap = player.CurrentMap.MapID
			player.CasinoPrevX = int(px)
			player.CasinoPrevY = int(py)
		}
	}

	targetMapID = strings.TrimSpace(targetMapID)
	// Destino vacío: preferir el mapa actual / ciudad del personaje antes que el field de Serial 0.
	if targetMapID == "" && player.CurrentMap != nil {
		targetMapID = strings.TrimSpace(player.CurrentMap.MapID)
	}
	if targetMapID == "" && player.Char != nil {
		targetMapID = strings.TrimSpace(player.Char.TownName)
	}
	if targetMapID == "" && h.fieldStore != nil {
		if f0, ok := h.fieldStore.GetFieldBySerial(0); ok && f0 != nil {
			targetMapID = f0.MapID
		}
	}

	var allowed bool
	var targetField *field.FieldEntry
	if force {
		if h.fieldStore != nil {
			if entry, ok := h.fieldStore.GetField(targetMapID); ok && entry != nil {
				targetField = entry
				allowed = true
			} else if h.mapManager != nil {
				if inst := h.mapManager.GetMap(targetMapID); inst != nil && inst.FieldEntry != nil {
					targetField = inst.FieldEntry
					allowed = true
				}
			}
		} else {
			allowed = targetMapID != ""
		}
	} else {
		allowed, targetField = h.canEnterField(player, targetMapID)
	}
	if !allowed {
		return false
	}
	// Limpiar estados incompatibles antes de warpear/summonear (Zone.exe ShinePlayer::so_LinkTo @ 0x0049ADD8):
	// MiniHouse/Rest, Booth, Trade, PendingItemUse, Mount, Duel, KQ y estado de NPC.
	h.cancelTradeSession(player)
	h.closePlayerBooth(player)
	h.cancelPendingItemUse(player)
	if player.State == 4 || player.TentID != 0 {
		if player.CurrentMap != nil {
			player.CurrentMap.FoldTent(player)
		} else {
			player.State = 1
			player.TentID = 0
		}
		if player.Client != nil {
			pw := protocol.NewPacketWriter(protocol.PROTO_NC_ACT_FOLDTENT_ACK)
			pw.WriteUint16(0x0A81)
			_ = player.Client.SendPacket(pw)
		}
	}
	if player.InsideMiniHouseOwner != 0 || (player.Char != nil) {
		h.cleanupPlayerMiniHouseOnDisconnect(player)
	}
	if player.DuelOpponentHandle != 0 {
		if opp := h.findPlayerByHandle(player.DuelOpponentHandle); opp != nil && opp.DuelOpponentHandle == player.MapObjectID {
			opp.DuelOpponentHandle = 0
		}
		player.DuelOpponentHandle = 0
	}
	if player.CurrentMap != nil && h.isPlayerOnKQMap(player) && !strings.EqualFold(player.CurrentMap.MapID, targetMapID) {
		h.sp_KQItemDrop(player)
		player.KQTeam = 0
	}
	// Desmontar automáticamente y limpiar ítems de evento/KQ (ItemInvenDel.shn) al cambiar de mapa
	if player.State == 6 || player.MoverHandle != 0 || player.ActiveRideItemID != 0 {
		h.dismountPlayerMover(player.Client, player)
	}
	if player.State != 3 {
		player.State = 1
	}
	h.cleanupEventAndKQItems(player)
	h.resetPlayerNPCState(player)

	var targetZoneNo uint16 = 1
	var targetMapSerial uint16
	if h.multiNode {
		targetZoneNo = h.zoneNo
	}
	if targetField != nil {
		targetMapSerial = uint16(targetField.Serial)
		targetZoneNo = uint16(targetField.Fiesta)
		if h.multiNode {
			if targetZoneNo == 99 {
				targetZoneNo = 0
			}
		} else if targetZoneNo == 0 {
			targetZoneNo = 1
		}
	}

	// Aplicar AbStateSaveTypeInfo.shn (IsSaveLink == 0 se limpia al cambiar de mapa)
	h.clearPlayerAbStatesOnMapLink(player)

	// Si el mapa destino está en otra zona (inter-zone transfer -> PROTO_NC_MAP_LINKOTHER_CMD 0x180A, sizeof=30, wire=32)
	if (h.multiNode || h.zoneNo > 0) && targetZoneNo != h.zoneNo && h.charRepo != nil {
		ip, port, isOnline, err := h.charRepo.ResolveMapEndpoint(h.worldID, targetZoneNo)
		if err == nil && isOnline && ip != "" && port > 0 {
			h.savePlayerAbStatesForLink(player)
			randomID := uint16(time.Now().UnixNano() & 0xFFFF)
			if randomID == 0 {
				randomID = 1
			}
			userNo := player.AccountID
			if userNo == 0 && player.Char != nil {
				userNo = player.Char.AccountID
			}
			userName := player.Username
			if userName == "" && player.Char != nil {
				userName = player.Char.Name
			}
			_ = h.charRepo.SaveCharLink(player.Char.ID, targetMapID, x, y)
			_ = h.charRepo.IssueZoneTransfer(
				h.worldID, targetZoneNo, userNo, userName,
				player.Char.ID, player.Char.Name, randomID, player.Admin,
				player.Client.RemoteIP(), targetMapID, x, y,
			)

			log.Printf("[Zone][%s] Inter-zone warp for '%s' to zone %d (%s:%d) map '%s' (%d, %d)",
				player.Client.RemoteAddr(), player.Char.Name, targetZoneNo, ip, port, targetMapID, x, y)

			// wms_NC_MAP_LINKRESERVE_ACK -> PROTO_NC_MAP_LINKOTHER_CMD (0x180A, 32B wire = PROTO_NC_CHAR_REVIVEOTHER_CMD 30B)
			linkOther := protocol.NewPacketWriter(protocol.PROTO_NC_MAP_LINKOTHER_CMD)
			linkOther.WriteUint16(h.resolveClientMapID(targetMapID, targetMapSerial))
			linkOther.WriteUint32(uint32(x))
			linkOther.WriteUint32(uint32(y))
			writeFixedStr(linkOther, ip, 16)
			linkOther.WriteUint16(port)
			linkOther.WriteUint16(player.MapObjectID)
			_ = player.Client.SendPacket(linkOther)

			oldMap := player.CurrentMap
			h.PreparePetLinkResummon(player)
			if oldMap != nil {
				oldMap.RemovePlayer(player)
			}
			player.Client.Close()
			return true
		}
	}

	// Mismo nodo de zona: Zone.exe ShinePlayer::so_LinkTo (@ 0x0049B225) y ac_summonplayer (@ 0x0041C0DC)
	// siempre remueven al jugador del mapa y envían PROTO_NC_MAP_LINKSAME_CMD (0x1809, sizeof=10, wire=12)
	// incluso cuando el destino es el mismo mapa, para que el cliente recargue limpiamente en (x, y).
	oldMap := player.CurrentMap
	prevX, prevY := player.Char.XPos, player.Char.YPos

	h.PreparePetLinkResummon(player)
	if oldMap != nil {
		oldMap.RemovePlayer(player)
	}

	var newMap *ZoneMap
	if h.fieldStore != nil && h.mapManager != nil && h.mapManager.ClusterManager != nil {
		if tm := h.fieldStore.TutorialMap(); tm != nil && strings.EqualFold(tm.MapID, targetMapID) {
			newMap = h.mapManager.ClusterManager.EnterTutorialMapCluster(h.mapManager, player)
		}
	}
	if newMap == nil {
		newMap = h.mapManager.GetOrCreateMap(targetMapID)
	}
	// Preservar posición de retorno antes de ingresar a una instancia efímera (nunca corromper TownName en MySQL)
	if oldMap != nil && !IsEphemeralMap(oldMap) && IsEphemeralMap(newMap) {
		player.PreInstanceReturnMap = oldMap.EffectiveBaseMapID()
		player.PreInstanceReturnX = prevX
		player.PreInstanceReturnY = prevY
	} else if !IsEphemeralMap(newMap) {
		player.PreInstanceReturnMap = ""
		player.PreInstanceReturnX = 0
		player.PreInstanceReturnY = 0
	}
	player.CurrentMap = newMap
	if !IsEphemeralMap(newMap) {
		player.Char.TownName = newMap.MapID
	}
	player.Char.XPos = x
	player.Char.YPos = y
	player.Char.TCharacterState.XPos = x
	player.Char.TCharacterState.YPos = y
	player.Char.TCharacterState.Rotation = rotation
	player.Rotation = rotation
	player.LastWarpTime = time.Now()

	if h.charRepo != nil && player.Char != nil {
		if h.isPlayerOnKQMap(player) {
			if oldMap != nil {
				h.SavePreKQReturnPos(player, oldMap.MapID, prevX, prevY)
			}
			_, _, _, _, _, _, _, _ = h.so_SaveLocation(player) // exe: 0x004542F0
			// Preservar coordenadas vivas en el mapa KQ (el repo en memoria comparte *database.Character).
			player.Char.XPos = x
			player.Char.YPos = y
			player.Char.TCharacterState.XPos = x
			player.Char.TCharacterState.YPos = y
			player.Char.TCharacterState.Rotation = rotation
		} else if IsEphemeralMap(newMap) {
			retMap, retX, retY := SafeReturnPosForInstance(h, player, newMap)
			if retMap != "" {
				player.Char.TownName = retMap
				_ = h.charRepo.SaveCharLocation(player.Char.ID, retMap, retX, retY, rotation)
				player.Char.XPos = x
				player.Char.YPos = y
				player.Char.TCharacterState.XPos = x
				player.Char.TCharacterState.YPos = y
				player.Char.TCharacterState.Rotation = rotation
			}
		} else {
			_ = h.charRepo.SaveCharLocation(player.Char.ID, newMap.MapID, x, y, rotation)
		}
	}

	log.Printf("[Zone][%s] Player '%s' entering new map '%s' (%d, %d, Dir: %d)",
		player.Client.RemoteAddr(), player.Char.Name, newMap.MapID, x, y, rotation)

	newMap.AssignObjectID(player)
	if targetField == nil {
		// Sin FieldStore: usar el Serial con el que se instanció el mapa (nunca un 0 implícito).
		targetMapSerial = newMap.ID
	}
	linkSame := protocol.NewPacketWriter(protocol.PROTO_NC_MAP_LINKSAME_CMD)
	linkSame.WriteUint16(h.resolveClientMapID(newMap.MapID, targetMapSerial))
	linkSame.WriteUint32(uint32(x))
	linkSame.WriteUint32(uint32(y))
	_ = player.Client.SendPacket(linkSame)
	return true
}

// handleMultyLinkSelect procesa 0x181F (PROTO_NC_MAP_MULTY_LINK_SELECT_REQ -> sp_NC_MAP_MULTY_LINK_SELECT_REQ en Zone.pdb).
func (h *Handler) handleMultyLinkSelect(client *network.Client, pkt *protocol.Packet) {
	player, ok := h.getPlayer(client)
	if !ok || player == nil {
		return
	}

	linkMapName, err := pkt.Reader.ReadString(12)
	if err != nil {
		return
	}
	destMap := strings.TrimSpace(strings.TrimRight(linkMapName, "\x00"))

	// Validación de distancia si hay una sesión multi-link NPC activa (Zone.exe 0x0055B54D -> 0xF4240 = 1000^2 -> 0x202B)
	if player.OpenMultyLinkNPC != 0 && player.CurrentMap != nil {
		npc, found := player.CurrentMap.GetNPC(player.OpenMultyLinkNPC)
		if !found || npc == nil {
			h.resetPlayerNPCState(player)
			h.sendUint16Ack(client, protocol.PROTO_NC_MAP_MULTY_LINK_SELECT_ACK, 0x2029)
			return
		}
		if player.Char != nil {
			dx := int64(npc.X) - int64(player.Char.XPos)
			dy := int64(npc.Y) - int64(player.Char.YPos)
			if dx*dx+dy*dy > 0xF4240 {
				h.resetPlayerNPCState(player)
				h.sendUint16Ack(client, protocol.PROTO_NC_MAP_MULTY_LINK_SELECT_ACK, 0x202B)
				return
			}
		}
	}

	// Si hubo menú multi-link abierto con opciones explícitas, el destino debe estar en la lista
	if len(player.OpenMultyLinkOptions) > 0 {
		matched := false
		for _, opt := range player.OpenMultyLinkOptions {
			if strings.EqualFold(opt, destMap) {
				matched = true
				break
			}
		}
		if !matched {
			h.sendUint16Ack(client, protocol.PROTO_NC_MAP_MULTY_LINK_SELECT_ACK, 0x2029)
			return
		}
	}

	allowed, targetField := h.canEnterField(player, destMap)
	if !allowed {
		h.sendUint16Ack(client, protocol.PROTO_NC_MAP_MULTY_LINK_SELECT_ACK, 0x2029)
		return
	}

	// PROTO_NC_MAP_MULTY_LINK_SELECT_ACK (0x1820, wire len = 4, payload = 2)
	h.sendUint16Ack(client, protocol.PROTO_NC_MAP_MULTY_LINK_SELECT_ACK, 0)

	spawnX := 6208
	spawnY := 6405
	if targetField != nil && len(targetField.Respawn.Spots) > 0 {
		spawnX = targetField.Respawn.Spots[0].X
		spawnY = targetField.Respawn.Spots[0].Y
	}

	h.WarpPlayer(player, destMap, spawnX, spawnY, 0x55)
}

// handleTownPortal procesa 0x181A (PROTO_NC_MAP_TOWNPORTAL_REQ -> sp_NC_MAP_TOWNPORTAL_REQ en Zone.pdb).
func (h *Handler) handleTownPortal(client *network.Client, pkt *protocol.Packet) {
	player, ok := h.getPlayer(client)
	if !ok || player == nil {
		return
	}

	portalIndex, err := pkt.Reader.ReadByte()
	if err != nil {
		return
	}
	// sp_NC_MAP_TOWNPORTAL_REQ (0x0049FF2d): estado inválido (bitmask 0x46: 1, 2, 6) -> 0x19C2
	if player.State != 0 && player.State != 1 && player.State != 2 && player.State != 6 {
		h.sendUint16Ack(client, protocol.PROTO_NC_MAP_TOWNPORTAL_ACK, 0x19C2)
		return
	}
	// Validar LinkOut en el mapa actual
	if player.CurrentMap != nil && !CanMapLinkOut(player.CurrentMap) {
		h.sendUint16Ack(client, protocol.PROTO_NC_MAP_TOWNPORTAL_ACK, 0x19C3)
		return
	}
	// Validar dueño del portal si fue establecido explícitamente (0x0049FFA3)
	if player.ActiveTownPortalOwner != 0 && player.ActiveTownPortalOwner != player.MapObjectID {
		h.sendUint16Ack(client, protocol.PROTO_NC_MAP_TOWNPORTAL_ACK, 0x19C3)
		return
	}
	// Consultar destino oficial en TownPortal.shn por columna Index
	var targetMap string
	var spawnX, spawnY int
	var minLevel int
	var tpGroupNo int
	foundPortal := false
	if tbl := h.getSHN("TownPortal"); tbl != nil {
		for _, row := range tbl.Rows {
			if row.GetByte("Index") == portalIndex {
				targetMap = strings.TrimSpace(row.GetString("MapName"))
				minLevel = int(row.GetByte("MinLevel"))
				tpGroupNo = row.GetInt("TP_GroupNo")
				spawnX = row.GetInt("X")
				spawnY = row.GetInt("Y")
				foundPortal = targetMap != ""
				break
			}
		}
	}
	if !foundPortal {
		h.sendUint16Ack(client, protocol.PROTO_NC_MAP_TOWNPORTAL_ACK, 0x19C3)
		return
	}
	if player.HasActiveTownPortal && player.ActiveTownPortalGroup >= 0 && tpGroupNo != player.ActiveTownPortalGroup {
		h.sendUint16Ack(client, protocol.PROTO_NC_MAP_TOWNPORTAL_ACK, 0x19C3)
		return
	}
	if player.Char != nil && int(player.Char.Level) < minLevel {
		h.sendUint16Ack(client, protocol.PROTO_NC_MAP_TOWNPORTAL_ACK, 0x19C3)
		return
	}

	log.Printf("[Zone][%s] Town portal request (Index: %d -> %s %d,%d) from '%s'",
		client.RemoteAddr(), portalIndex, targetMap, spawnX, spawnY, player.Char.Name)

	allowed, targetField := h.canEnterField(player, targetMap)
	if !allowed || !CanMapLinkIn(targetField) {
		h.sendUint16Ack(client, protocol.PROTO_NC_MAP_TOWNPORTAL_ACK, 0x19C3)
		return
	}
	h.sendUint16Ack(client, protocol.PROTO_NC_MAP_TOWNPORTAL_ACK, 0x19C1)

	if spawnX == 0 && spawnY == 0 {
		spawnX, spawnY = 6208, 6405
		if targetField != nil && len(targetField.Respawn.Spots) > 0 {
			spawnX = targetField.Respawn.Spots[0].X
			spawnY = targetField.Respawn.Spots[0].Y
		}
	}
	h.WarpPlayer(player, targetMap, spawnX, spawnY, 0x55)
}

// handleWingFly procesa 0x1816 (PROTO_NC_MAP_WING_FLY_REQ -> sp_NC_MAP_WING_FLY_REQ @ 0x00589F00 en Zone.pdb).
func (h *Handler) handleWingFly(client *network.Client, pkt *protocol.Packet) {
	player, ok := h.getPlayer(client)
	if !ok || player == nil {
		return
	}

	where, err := pkt.Reader.ReadByte()
	if err != nil {
		return
	}
	// sp_NC_MAP_WING_FLY_REQ (0x00589FBC): estado inválido (bitmask 0x46: 1, 2, 6) -> 0x1146
	if player.State != 0 && player.State != 1 && player.State != 2 && player.State != 6 {
		h.sendUint16Ack(client, protocol.PROTO_NC_MAP_WING_FLY_ACK, 0x1146)
		return
	}
	// sp_CanRecallInThisMap (0x00589FE7): mapa bloqueado (!LinkOut) -> 0x1143
	if player.CurrentMap != nil && !CanMapLinkOut(player.CurrentMap) {
		h.sendUint16Ack(client, protocol.PROTO_NC_MAP_WING_FLY_ACK, 0x1143)
		return
	}

	// Recuperar ubicación guardada exactamente para el slot where (0x1814 -> 0x1816)
	loc, hasSaved := player.SavedWingLocations[where]
	if !hasSaved || loc.MapID == "" {
		h.sendUint16Ack(client, protocol.PROTO_NC_MAP_WING_FLY_ACK, 0x1143)
		return
	}

	log.Printf("[Zone][%s] Wing fly request (Where: %d -> %s %d,%d) from '%s'",
		client.RemoteAddr(), where, loc.MapID, loc.X, loc.Y, player.Char.Name)

	allowed, targetField := h.canEnterField(player, loc.MapID)
	if !allowed || !CanMapLinkIn(targetField) {
		h.sendUint16Ack(client, protocol.PROTO_NC_MAP_WING_FLY_ACK, 0x1143)
		return
	}
	h.sendUint16Ack(client, protocol.PROTO_NC_MAP_WING_FLY_ACK, 0x1141)
	h.WarpPlayer(player, loc.MapID, loc.X, loc.Y, 0x55)
}

// triggerRandomGateWarp implementa NPCRole_RandomMulti_Portal::nrb_Role (Zone.exe @ 0x004C3850)
// seleccionando uniformemente al azar entre todos los destinos habilitados en LinkTable.json para gateArg.
func (h *Handler) triggerRandomGateWarp(player *ZonePlayer, gateArg string) bool {
	if player == nil {
		return false
	}
	ns := h.npcStore
	if ns == nil && h.dataStore != nil {
		ns = h.dataStore.NPCStore
	}
	if ns == nil {
		return false
	}
	links := ns.GetLinksByArg(gateArg)
	if len(links) == 0 {
		h.triggerGateWarp(player, gateArg)
		return false
	}
	chosen := links[rand.Intn(len(links))]
	destMap := strings.TrimSpace(chosen.MapClient)
	if destMap == "" {
		destMap = strings.TrimSpace(chosen.MapServer)
	}
	if destMap == "" {
		return false
	}
	// Portales físicos RandomGate validan nivel en FieldLvCondition.shn pero permiten entrar a mapas con LinkIn=false (ej. GBHouse).
	if !isZoneGM(player) && player.Char != nil && player.Char.Level > 0 {
		if lvFrom, lvTo, okLv := LookupFieldLvCondition(h.dataStore, destMap, 1); okLv {
			if player.Char.Level < lvFrom || player.Char.Level > lvTo {
				return false
			}
		}
	}
	return h.WarpPlayerForce(player, destMap, int(chosen.X), int(chosen.Y), encodeCoordDir(chosen.Direct))
}

// sendCellChange implementa so_ply_ChangeCell (Zone.exe VA 0x518260):
//   - Si box == 8 ((location & 0xFC00) == 0x2000): envía PROTO_NC_ITEM_EQUIPCHANGE_CMD (0x3002)
//     (exchange: uint16, location: uint8, itemid: uint16 + attr si itemid != 0xFFFF)
//   - Si box != 8: envía PROTO_NC_ITEM_CELLCHANGE_CMD (0x3001)
//     (exchange: uint16, location: uint16, itemid: uint16 + attr si itemid != 0xFFFF)
func (h *Handler) sendCellChange(client *network.Client, box uint8, slot int16, it *database.Item, exchange uint16) {
	if box == 8 {
		pw := protocol.NewPacketWriter(protocol.PROTO_NC_ITEM_EQUIPCHANGE_CMD)
		pw.WriteUint16(exchange)
		pw.WriteByte(byte(slot))
		if it == nil || it.ItemID == 0xFFFF {
			pw.WriteUint16(0xFFFF)
		} else {
			pw.WriteUint16(it.ItemID)
			pw.WriteBytes(h.buildItemAttrFromDB(it))
		}
		_ = client.SendPacket(pw)
	} else {
		loc := (uint16(box) << 10) | (uint16(slot) & 0x03FF)
		pw := protocol.NewPacketWriter(protocol.PROTO_NC_ITEM_CELLCHANGE_CMD)
		pw.WriteUint16(exchange)
		pw.WriteUint16(loc)
		if it == nil || it.ItemID == 0xFFFF {
			pw.WriteUint16(0xFFFF)
		} else {
			pw.WriteUint16(it.ItemID)
			pw.WriteBytes(h.buildItemAttrFromDB(it))
		}
		_ = client.SendPacket(pw)
	}
}

func (h *Handler) findItemAt(charID int, box uint8, slot int16) *database.Item {
	if h.charRepo == nil {
		return nil
	}
	items, err := h.charRepo.GetCharacterItems(charID)
	if err != nil {
		return nil
	}
	for _, it := range items {
		st := it.StorageType
		if st == 0 {
			st = 8
		}
		if st == box && it.Storage == slot {
			return it
		}
	}
	return nil
}

func (h *Handler) findFreeInvenSlot(charID int) (int16, bool) {
	if h.charRepo == nil {
		return 0, false
	}
	items, err := h.charRepo.GetCharacterItems(charID)
	if err != nil {
		return 0, false
	}
	used := make(map[int16]bool)
	for _, it := range items {
		if it.StorageType == 9 {
			used[it.Storage] = true
		}
	}
	maxSlots := h.charBagMaxSlots(charID, 9)
	for slot := int16(0); slot < maxSlots; slot++ {
		if !used[slot] {
			return slot, true
		}
	}
	return 0, false
}

// recalcPlayerEquipStatsFromDB carga los ítems equipados (Box 8) y sus opciones/mejoras de tItemOptions,
// actualiza Char.Equips / Char.EquipUpgrades y recalcula stats de equipo + upgrades + opciones + MaxHP/MaxSP.
func (h *Handler) recalcPlayerEquipStatsFromDB(player *ZonePlayer) {
	if player == nil || player.Char == nil {
		return
	}
	if h.charRepo == nil {
		player.RecalculateEquipmentStatsWithDetails(h.itemStore, h.dataStore, nil, nil)
		return
	}
	items, err := h.charRepo.GetCharacterItems(player.Char.ID)
	if err != nil {
		player.RecalculateEquipmentStatsWithDetails(h.itemStore, h.dataStore, nil, nil)
		return
	}
	equips := make(map[byte]uint16)
	upgrades := make(map[byte]byte)
	var eqItems []*database.Item
	optsByKey := make(map[int64]map[int16]int64)
	for _, it := range items {
		if it == nil {
			continue
		}
		st := it.StorageType
		if st == 0 {
			st = 8
		}
		if st == 8 {
			slot := byte(it.Storage)
			equips[slot] = it.ItemID
			eqItems = append(eqItems, it)
			if opts, oerr := h.charRepo.GetItemOptions(it.ItemKey); oerr == nil && len(opts) > 0 {
				optsByKey[it.ItemKey] = opts
				if upg, ok := opts[iotUpgradeGrade]; ok && upg > 0 {
					upgrades[slot] = byte(upg)
				}
			}
		}
	}
	player.Char.Equips = equips
	player.Char.EquipUpgrades = upgrades
	player.RecalculateEquipmentStatsWithDetails(h.itemStore, h.dataStore, eqItems, optsByKey)
	h.applyActiveMoverAbilityBonus(player)
	player.ActiveSetEffects = h.evaluateEquippedSetEffects(player, eqItems)
	h.rebuildPlayerItemActions(player, eqItems, optsByKey)
	player.RecalculatePassiveStats(h.dataStore)
	h.CheckToggleSkillsWeaponChange(player)
}

// syncPlayerEquipsAndStats actualiza el mapa de equipos del jugador, recalcula stats de equipo
// (incluyendo upgrades, opciones de ítems, MH/MB y MaxHP/MaxSP sin pisar bonos de AbState)
// y envía PROTO_NC_CHAR_CHANGEPARAMCHANGE_CMD (0x1035) por cada parámetro que haya cambiado (c_compare @ 0x004C96F0).
func (h *Handler) syncPlayerEquipsAndStats(player *ZonePlayer) {
	if player == nil || player.Char == nil || h.charRepo == nil {
		return
	}
	oldSnap := snapshotPlayerParams(player)
	h.recalcPlayerEquipStatsFromDB(player)
	sendPlayerParamDiffs(player, oldSnap)

	// Clampear CurHP / CurSP si bajó EffectiveMaxHP / EffectiveMaxSP (ej. al desequipar ítems +HP/+SP o vencer buffs)
	effMaxHP := int(player.EffectiveMaxHP())
	effMaxSP := int(player.EffectiveMaxSP())
	hpClamped := false
	spClamped := false
	if effMaxHP > 0 && player.Char.CurHP > effMaxHP {
		player.Char.CurHP = effMaxHP
		player.Char.TCharacterState.HP = effMaxHP
		hpClamped = true
	}
	if effMaxSP > 0 && player.Char.CurSP > effMaxSP {
		player.Char.CurSP = effMaxSP
		player.Char.TCharacterState.SP = effMaxSP
		spClamped = true
	}
	if hpClamped {
		h.sendPlayerHPUpdate(player)
	}
	if spClamped {
		h.sendPlayerSPUpdate(player)
	}
}

// broadcastEquipAppearance transmite el cambio visual de equipamiento al mapa según Zone.exe iac_equipbriefinfo:
//   - Slot 12 (Weapon):        PROTO_NC_BRIEFINFO_CHANGEWEAPON_CMD (0x1C05, 9B)  [0x0063F820]
//   - Slot 11 (CostumeShield): PROTO_NC_BRIEFINFO_CHANGEDECORATE_CMD (0x1C02, 5B) [0x0063F910]
//   - Otros slots:             PROTO_NC_BRIEFINFO_CHANGEUPGRADE_CMD (0x1C03, 6B)  [0x0063F8D0]
// Respeta prioridad visual Vanity (31..44) sobre el slot clásico espejo; el slot 30 (Omamori) no tiene malla 3D.
func (h *Handler) broadcastEquipAppearance(player *ZonePlayer, equipSlot byte, itemID uint16, upgrade byte) {
	if player == nil || player.CurrentMap == nil {
		return
	}
	if equipSlot == Slot_Omamori {
		return
	}
	wireSlot := equipSlot
	if IsVanitySlot(equipSlot) {
		wireSlot = VanityToClassicSlot(equipSlot)
		if wireSlot == 0 {
			return
		}
	} else if vanitySlot := ClassicToVanitySlot(equipSlot); vanitySlot != 0 && player.Char != nil {
		if vid := player.Char.GetEquip(vanitySlot); vid != 0 && vid != 0xFFFF {
			// Un Vanity equipado mantiene prioridad visual frente al costume clásico
			return
		}
	}
	if wireSlot == slotWeapon {
		pw := protocol.NewPacketWriter(protocol.PROTO_NC_BRIEFINFO_CHANGEWEAPON_CMD)
		pw.WriteUint16(player.MapObjectID) // handle
		pw.WriteUint16(itemID)             // item
		pw.WriteByte(upgrade)              // upgrade
		pw.WriteByte(wireSlot)             // nSlotNum
		pw.WriteUint16(0xFFFF)             // currentmobid
		pw.WriteByte(0)                    // currentkilllevel
		player.CurrentMap.Broadcast(pw, 0)
	} else if wireSlot == Slot_CostumeShield {
		pw := protocol.NewPacketWriter(protocol.PROTO_NC_BRIEFINFO_CHANGEDECORATE_CMD)
		pw.WriteUint16(player.MapObjectID) // handle
		pw.WriteUint16(itemID)             // item
		pw.WriteByte(wireSlot)             // nSlotNum
		player.CurrentMap.Broadcast(pw, 0)
	} else {
		pw := protocol.NewPacketWriter(protocol.PROTO_NC_BRIEFINFO_CHANGEUPGRADE_CMD)
		pw.WriteUint16(player.MapObjectID) // handle
		pw.WriteUint16(itemID)             // item
		pw.WriteByte(upgrade)              // upgrade
		pw.WriteByte(wireSlot)             // nSlotNum
		player.CurrentMap.Broadcast(pw, 0)
	}
}

// broadcastUnequipAppearance transmite PROTO_NC_BRIEFINFO_UNEQUIP_CMD (0x1C04, 3B) al mapa.
// Si se desequipa un Vanity (31..44) y existe un costume clásico en el slot espejo, restaura visualmente el clásico.
func (h *Handler) broadcastUnequipAppearance(player *ZonePlayer, equipSlot byte) {
	if player == nil || player.CurrentMap == nil {
		return
	}
	if equipSlot == Slot_Omamori {
		return
	}
	wireSlot := equipSlot
	if IsVanitySlot(equipSlot) {
		wireSlot = VanityToClassicSlot(equipSlot)
		if wireSlot == 0 {
			return
		}
		if player.Char != nil {
			if classicID := player.Char.GetEquip(wireSlot); classicID != 0 && classicID != 0xFFFF {
				h.broadcastEquipAppearance(player, wireSlot, classicID, 0)
				return
			}
		}
	} else if vanitySlot := ClassicToVanitySlot(equipSlot); vanitySlot != 0 && player.Char != nil {
		if vid := player.Char.GetEquip(vanitySlot); vid != 0 && vid != 0xFFFF {
			// El Vanity sigue visible; no desequipar la malla 3D
			return
		}
	}
	pw := protocol.NewPacketWriter(protocol.PROTO_NC_BRIEFINFO_UNEQUIP_CMD)
	pw.WriteUint16(player.MapObjectID) // handle
	pw.WriteByte(wireSlot)             // slot
	player.CurrentMap.Broadcast(pw, 0)
}

// checkItemStateMask valida el bitmask oficial de estado de jugador de Zone.exe ((1 << exeState) & mask).
// Mapea Go State 0/1/2 -> exe state 2 (Normal/InGame), 3 -> Dead, 4 -> Resting, 5 -> Vendor, 6 -> Booth/Mount.
func checkItemStateMask(p *ZonePlayer, mask uint8) bool {
	if p == nil {
		return false
	}
	exeState := p.State
	if exeState == 0 || exeState == 1 {
		exeState = 2
	}
	if exeState >= 8 {
		return false
	}
	return ((uint8(1) << exeState) & mask) != 0
}

func bagMaxSlots(box uint8) int16 {
	switch box {
	case 8:
		return 45 // 0..29 clásicos + 30 (Omamori) + 31..44 (Vanity / Permanent Costume)
	case 9:
		return 48 // Zone.exe ItemInventory::vtable[+4] @ 0x00643030: (0*3 + 6) * 8 = 48 (2 mochilas base de 24 slots)
	case 6:
		return 576 // 16 páginas * 36 slots (so_accountstoragefill 0x44C530)
	case 4:
		return 144
	case 18:
		return 288 // Void Storage / Extra CS Inventory (2 tabs * 144 slots)
	case 0, 2, 3, 13, 14, 15, 16:
		return 256
	default:
		return 0
	}
}

// bagPhysicalMaxSlots devuelve el tamaño físico del contenedor (Zone.exe ItemInventory::vtable[+8] @ 0x00643060: 0xC0 = 192).
// Se usa para validar slots de origen/lectura (permitiendo retirar ítems de mochilas o páginas de depósito expiradas).
func bagPhysicalMaxSlots(box uint8) int16 {
	switch box {
	case 9:
		return 192 // 8 mochilas * 24 slots = 0xC0
	case 6:
		return 720 // 20 páginas * 36 slots
	case 13:
		return 384 // 16 páginas * 24 slots
	default:
		return bagMaxSlots(box)
	}
}

// playerBagMaxSlots devuelve la capacidad de slots habilitados del jugador para `box`,
// replicando Zone.exe ItemInventory::vtable[+4] @ 0x00643030 para Box 9 (48 + ExtraInvenPages*24, tope 192),
// almacén Box 6 (EffectEnum=3 AddStorageBox / EffectEnum=46 AccountExtend, tope 720) y almacén de gremio Box 13 (EffectEnum=43, tope 384).
func playerBagMaxSlots(player *ZonePlayer, box uint8) int16 {
	base := bagMaxSlots(box)
	if player == nil {
		return base
	}
	switch box {
	case 9:
		if player.ChargedBonuses.ExtraInvenPages > 0 {
			ext := base + int16(player.ChargedBonuses.ExtraInvenPages)*24
			if ext > 192 {
				ext = 192
			}
			return ext
		}
	case 6:
		extraPages := player.ChargedBonuses.ExtraStoragePages
		if player.ChargedBonuses.AccountStorageExtended {
			extraPages++
		}
		if extraPages > 0 {
			ext := base + int16(extraPages)*36
			if ext > 720 {
				ext = 720
			}
			return ext
		}
	case 13:
		if player.ChargedBonuses.ExtraGuildStoragePages > 0 {
			ext := base + int16(player.ChargedBonuses.ExtraGuildStoragePages)*24
			if ext > 384 {
				ext = 384
			}
			return ext
		}
	}
	return base
}

func (h *Handler) charBagMaxSlots(charID int, box uint8) int16 {
	if h != nil {
		if p := h.findPlayerByCharID(charID); p != nil {
			return playerBagMaxSlots(p, box)
		}
	}
	return bagMaxSlots(box)
}

func isRelocFromBox(box uint8) bool {
	switch box {
	case 0, 2, 3, 4, 6, 9, 13, 14, 15, 16, 18:
		return true
	default:
		return false
	}
}

func isRelocToBox(box uint8) bool {
	switch box {
	case 0, 3, 6, 9, 13, 14, 16, 18:
		return true
	default:
		return false
	}
}

func isSplitFromBox(box uint8) bool {
	switch box {
	case 0, 4, 6, 9, 18:
		return true
	default:
		return false
	}
}

func isSplitToBox(box uint8) bool {
	switch box {
	case 0, 6, 9, 18:
		return true
	default:
		return false
	}
}

func isDropAllowedBox(box uint8) bool {
	switch box {
	case 3, 8, 9, 13, 14, 16:
		return true
	default:
		return false
	}
}

func (h *Handler) canRelocBetweenBoxes(it *database.Item, fromBox, toBox uint8) bool {
	if it == nil || fromBox == toBox {
		return true
	}
	if toBox == 6 || toBox == 4 {
		rule := h.getBelongRule(it.ItemID)
		if rule.NoStorage || h.isItemBound(it) {
			return false
		}
	}
	return true
}

// isItemDuringUse verifica igc_ChargedDuringUse (montura activa o mascota invocada).
func (h *Handler) isItemDuringUse(player *ZonePlayer, it *database.Item) bool {
	if it == nil {
		return false
	}
	if player != nil {
		if player.ActiveMoverItemKey > 0 && player.ActiveMoverItemKey == it.ItemKey {
			return true
		}
		if h.IsPetItemSummoned(player, it.ItemKey) {
			return true
		}
	}
	if h.charRepo != nil && it.ItemKey > 0 {
		if opts, err := h.charRepo.GetItemOptions(it.ItemKey); err == nil {
			if opts[iotDuringRide] != 0 || opts[iotDuringPetSummon] != 0 {
				return true
			}
		}
	}
	return false
}

func (h *Handler) findFreeInvenSlotExcluding(charID int, exclude int16) (int16, bool) {
	if h.charRepo == nil {
		return 0, false
	}
	items, err := h.charRepo.GetCharacterItems(charID)
	if err != nil {
		return 0, false
	}
	used := make(map[int16]bool)
	for _, it := range items {
		if it.StorageType == 9 {
			used[it.Storage] = true
		}
	}
	maxSlots := h.charBagMaxSlots(charID, 9)
	for slot := int16(0); slot < maxSlots; slot++ {
		if slot == exclude {
			continue
		}
		if !used[slot] {
			return slot, true
		}
	}
	return 0, false
}

// sp_ArrangeInven_nClassifyGrade (Zone.exe VA 0x00560DF0..0x00560E58)
func classifyArrangeGrade(grade uint32) uint8 {
	switch grade {
	case 0:
		return 7
	case 1:
		return 6
	case 2:
		return 5
	case 3:
		return 3
	case 4:
		return 0
	case 5:
		return 4
	case 6:
		return 2
	case 7:
		return 1
	default:
		return 7
	}
}

// sp_Send_NC_ITEM_SOMEONEPICK_CMD (Zone.exe VA 0x0052F0E0..0x0052F1A9)
func (h *Handler) broadcastSomeonePick(player *ZonePlayer, itemID uint16, lot uint32) {
	if player == nil || player.Char == nil || player.CurrentMap == nil {
		return
	}
	pw := protocol.NewPacketWriter(protocol.PROTO_NC_ITEM_SOMEONEPICK_CMD)
	pw.WriteString(player.Char.Name, 20)
	pw.WriteUint16(itemID)
	pw.WriteUint32(lot)
	player.CurrentMap.Broadcast(pw, 0)
}

// handleItemReloc implementa sp_NC_ITEM_RELOC_REQ (0x300B, VA 0x00537170) y sp_ItemReloc (VA 0x00536780):
//   - Valida bitmask 0x56, tablas de cajas permitidas (Box 8 prohibido -> 0x0243, TO Box 4 -> 0x0246),
//     bounds -> 0x0244, origen vacío -> 0x0245, iba_CanInvenReloc -> 0x024A.
//   - Fusiona stacks en todas las cajas válidas o intercambia/mueve.
//   - Envía PROTO_NC_ITEM_RELOC_ACK (0x300C) con err = 0x0241 en éxito.
func (h *Handler) handleItemReloc(client *network.Client, pkt *protocol.Packet) {
	player, ok := h.getPlayer(client)
	if !ok || player == nil || player.Char == nil || h.charRepo == nil {
		return
	}

	fromLoc, err := pkt.Reader.ReadUint16()
	if err != nil {
		return
	}
	toLoc, err := pkt.Reader.ReadUint16()
	if err != nil {
		return
	}

	sendRelocErr := func(code uint16) {
		ack := protocol.NewPacketWriter(protocol.PROTO_NC_ITEM_RELOC_ACK)
		ack.WriteUint16(code)
		_ = client.SendPacket(ack)
	}

	fromBox := uint8(fromLoc >> 10)
	fromSlot := int16(fromLoc & 0x03FF)
	toBox := uint8(toLoc >> 10)
	toSlot := int16(toLoc & 0x03FF)

	// sp_NC_ITEM_RELOC_REQ (0x005371E7): bitmask 0x56 (estados 1, 2, 4, 6)
	if !checkItemStateMask(player, 0x56) || player.ActiveTrade != nil || player.ActiveBooth != nil {
		sendRelocErr(0x0242)
		return
	}

	// sp_ItemReloc (0x005370E4 / 0x00537128): validación de cajas FROM y TO
	if !isRelocFromBox(fromBox) {
		sendRelocErr(0x0243)
		return
	}
	if toBox == 4 {
		sendRelocErr(0x0246)
		return
	}
	if !isRelocToBox(toBox) {
		sendRelocErr(0x0243)
		return
	}
	// Box 6 requiere depósito abierto o StorageAnywhere (salvo que ya esté en otra caja)
	if (fromBox == 6 || toBox == 6) && !player.AccountStorageOpen && player.OpenNPCMobID == 0 && !player.ChargedBonuses.StorageAnywhere {
		sendRelocErr(0x0242)
		return
	}

	// Bounds de slot (0x00536BA4..0x00536BDF -> 0x0244):
	// origen valida contra capacidad física (permite sacar ítems de mochilas expiradas), destino contra mochilas habilitadas.
	if fromSlot < 0 || fromSlot >= bagPhysicalMaxSlots(fromBox) || toSlot < 0 || toSlot >= playerBagMaxSlots(player, toBox) {
		sendRelocErr(0x0244)
		return
	}

	if fromBox == toBox && fromSlot == toSlot {
		sendRelocErr(0x0241)
		return
	}

	srcItem := h.findItemAt(player.Char.ID, fromBox, fromSlot)
	if srcItem == nil {
		sendRelocErr(0x0245) // 0x00536D90..0x00536DC3: celda origen vacía
		return
	}

	dstItem := h.findItemAt(player.Char.ID, toBox, toSlot)

	// igc_ChargedDuringUse: no mover entre cajas un ítem en uso activo (montura / mascota) -> 0x0242
	if fromBox != toBox && (h.isItemDuringUse(player, srcItem) || (dstItem != nil && h.isItemDuringUse(player, dstItem))) {
		sendRelocErr(0x0242)
		return
	}

	// iba_CanInvenReloc (0x00536C1F..0x00536CB5 -> 0x024A)
	if !h.canRelocBetweenBoxes(srcItem, fromBox, toBox) {
		sendRelocErr(0x024A)
		return
	}
	if dstItem != nil && !h.canRelocBetweenBoxes(dstItem, toBox, fromBox) {
		sendRelocErr(0x024A)
		return
	}

	if fromBox == 2 && dstItem != nil {
		// Box 2 (Reward Inventory) es solo origen: solo fusiona si cabe entero en stack compatible
		mergedAll := false
		if dstItem.ItemID == srcItem.ItemID && h.itemStore != nil {
			if info, ok := h.itemStore.GetItemInfo(srcItem.ItemID); ok && info != nil && info.MaxLot > 1 {
				srcLot := uint32(srcItem.Flags)
				if srcLot == 0 {
					srcLot = 1
				}
				dstLot := uint32(dstItem.Flags)
				if dstLot == 0 {
					dstLot = 1
				}
				if srcLot+dstLot <= info.MaxLot {
					dstItem.Flags = int32(srcLot + dstLot)
					_ = h.charRepo.UpdateItemFlags(dstItem.ItemKey, int(dstItem.Flags))
					_ = h.charRepo.DeleteItem(srcItem.ItemKey)
					h.sendCellChange(client, fromBox, fromSlot, nil, 0xFFFF)
					h.sendCellChange(client, toBox, toSlot, dstItem, 0xFFFF)
					mergedAll = true
				}
			}
		}
		if !mergedAll {
			sendRelocErr(0x0243)
			return
		}
		sendRelocErr(0x0241)
		return
	}

	if dstItem == nil {
		_ = h.charRepo.SetItemStorage(srcItem.ItemKey, toBox, toSlot)
		srcItem.StorageType = toBox
		srcItem.Storage = toSlot

		h.sendCellChange(client, fromBox, fromSlot, nil, 0xFFFF)
		h.sendCellChange(client, toBox, toSlot, srcItem, 0xFFFF)
	} else if dstItem.ItemID == srcItem.ItemID {
		// Fusiona stacks en todas las cajas válidas (0x00536E93..0x0053706E)
		maxLot := uint32(1)
		if h.itemStore != nil {
			if info, ok := h.itemStore.GetItemInfo(srcItem.ItemID); ok && info != nil && info.MaxLot > 1 {
				maxLot = info.MaxLot
			}
		}
		srcLot := uint32(srcItem.Flags)
		if srcLot == 0 {
			srcLot = 1
		}
		dstLot := uint32(dstItem.Flags)
		if dstLot == 0 {
			dstLot = 1
		}

		if maxLot > 1 && dstLot < maxLot {
			total := srcLot + dstLot
			if total <= maxLot {
				dstItem.Flags = int32(total)
				_ = h.charRepo.UpdateItemFlags(dstItem.ItemKey, int(dstItem.Flags))
				_ = h.charRepo.DeleteItem(srcItem.ItemKey)
				h.sendCellChange(client, fromBox, fromSlot, nil, 0xFFFF)
				h.sendCellChange(client, toBox, toSlot, dstItem, 0xFFFF)
			} else {
				dstItem.Flags = int32(maxLot)
				srcItem.Flags = int32(total - maxLot)
				_ = h.charRepo.UpdateItemFlags(dstItem.ItemKey, int(dstItem.Flags))
				_ = h.charRepo.UpdateItemFlags(srcItem.ItemKey, int(srcItem.Flags))
				h.sendCellChange(client, fromBox, fromSlot, srcItem, 0xFFFF)
				h.sendCellChange(client, toBox, toSlot, dstItem, 0xFFFF)
			}
		} else {
			_ = h.charRepo.ExchangeItemStorage(srcItem.ItemKey, toBox, toSlot, dstItem.ItemKey, fromBox, fromSlot)
			srcItem.StorageType = toBox
			srcItem.Storage = toSlot
			dstItem.StorageType = fromBox
			dstItem.Storage = fromSlot
			h.sendCellChange(client, toBox, toSlot, srcItem, fromLoc)
			h.sendCellChange(client, fromBox, fromSlot, dstItem, toLoc)
		}
	} else {
		_ = h.charRepo.ExchangeItemStorage(srcItem.ItemKey, toBox, toSlot, dstItem.ItemKey, fromBox, fromSlot)
		srcItem.StorageType = toBox
		srcItem.Storage = toSlot
		dstItem.StorageType = fromBox
		dstItem.Storage = fromSlot
		h.sendCellChange(client, toBox, toSlot, srcItem, fromLoc)
		h.sendCellChange(client, fromBox, fromSlot, dstItem, toLoc)
	}

	sendRelocErr(0x0241)
}

// handleItemSplit implementa sp_NC_ITEM_SPLIT_REQ (0x300D, VA 0x00539A40) y gds_NC_ITEMDB_SPLITSUC_ACK (VA 0x00539740):
//   - Bitmask 0x56 -> 0x0442; fromLoc == toLoc -> 0x0445 antes de box checks
//   - Cajas válidas: FROM {0,4,6,9}, TO {0,6,9} (TO Box 4 -> 0x044C, inválido -> 0x0444, Box 6 cerrado -> 0x0443)
//   - Bounds -> 0x0445; iba_CanInvenReloc -> 0x300C con 0x024A; unsigned splitLot >= curLot -> 0x0449
func (h *Handler) handleItemSplit(client *network.Client, pkt *protocol.Packet) {
	player, ok := h.getPlayer(client)
	if !ok || player == nil || player.Char == nil || h.charRepo == nil {
		return
	}

	fromLoc, err := pkt.Reader.ReadUint16()
	if err != nil {
		return
	}
	toLoc, err := pkt.Reader.ReadUint16()
	if err != nil {
		return
	}
	splitLot, err := pkt.Reader.ReadUint32()
	if err != nil {
		return
	}

	sendSplitErr := func(code uint16) {
		ack := protocol.NewPacketWriter(protocol.PROTO_NC_ITEM_SPLIT_ACK)
		ack.WriteUint16(code)
		_ = client.SendPacket(ack)
	}

	// 0x00539AC5..0x00539B0B: bitmask 0x56 -> 0x0442
	if !checkItemStateMask(player, 0x56) || player.ActiveTrade != nil || player.ActiveBooth != nil {
		sendSplitErr(0x0442)
		return
	}

	// 0x00539B6E..0x00539B92: fromLoc == toLoc -> 0x0445 antes de box checks
	if fromLoc == toLoc {
		sendSplitErr(0x0445)
		return
	}

	fromBox := uint8(fromLoc >> 10)
	fromSlot := int16(fromLoc & 0x03FF)
	toBox := uint8(toLoc >> 10)
	toSlot := int16(toLoc & 0x03FF)

	// 0x0053A570 / 0x0053A598: cajas permitidas {0, 4 (FROM), 6, 9}
	if !isSplitFromBox(fromBox) {
		sendSplitErr(0x0444)
		return
	}
	if toBox == 4 {
		sendSplitErr(0x044C)
		return
	}
	if !isSplitToBox(toBox) {
		sendSplitErr(0x0444)
		return
	}
	// 0x00539BCD..0x00539BE9: Box 6 requiere storage abierto -> 0x0443
	if (fromBox == 6 || toBox == 6) && !player.AccountStorageOpen && player.OpenNPCMobID == 0 && !player.ChargedBonuses.StorageAnywhere {
		sendSplitErr(0x0443)
		return
	}

	// 0x00539ED0..0x00539F93: slot bounds -> 0x0445
	if fromSlot < 0 || fromSlot >= bagPhysicalMaxSlots(fromBox) || toSlot < 0 || toSlot >= playerBagMaxSlots(player, toBox) {
		sendSplitErr(0x0445)
		return
	}

	srcItem := h.findItemAt(player.Char.ID, fromBox, fromSlot)
	if srcItem == nil {
		sendSplitErr(0x0448)
		return
	}
	dstItem := h.findItemAt(player.Char.ID, toBox, toSlot)
	if dstItem != nil {
		sendSplitErr(0x0446)
		return
	}

	// 0x0053A060..0x0053A0B5: iba_CanInvenReloc -> PROTO_NC_ITEM_RELOC_ACK (0x300C) con 0x024A
	if !h.canRelocBetweenBoxes(srcItem, fromBox, toBox) {
		relocAck := protocol.NewPacketWriter(protocol.PROTO_NC_ITEM_RELOC_ACK)
		relocAck.WriteUint16(0x024A)
		_ = client.SendPacket(relocAck)
		return
	}

	// 0x0053A0E2..0x0053A0E4: comparación unsigned splitLot >= curLot -> 0x0449
	curLot := uint32(srcItem.Flags)
	if splitLot == 0 || splitLot >= curLot {
		sendSplitErr(0x0449)
		return
	}

	srcItem.Flags = int32(curLot - splitLot)
	_ = h.charRepo.UpdateItemFlags(srcItem.ItemKey, int(srcItem.Flags))

	newItem := &database.Item{StorageType: toBox, Owner: player.Char.ID, Storage: int16(toSlot), ItemID: srcItem.ItemID, Flags: int32(splitLot)}
	err = h.charRepo.CreateItem(newItem)
	if err != nil {
		sendSplitErr(0x0442)
		return
	}
	if srcOpts, oerr := h.charRepo.GetItemOptions(srcItem.ItemKey); oerr == nil && len(srcOpts) > 0 {
		for k, v := range srcOpts {
			_ = h.charRepo.SetItemOption(newItem.ItemKey, k, v)
		}
	} else {
		h.initItemDefaultOptions(newItem)
	}

	h.sendCellChangeFull(client, fromBox, fromSlot, srcItem, 0xFFFF)
	h.sendCellChangeFull(client, toBox, toSlot, newItem, 0xFFFF)

	sendSplitErr(0x0441)
}

// handleItemEquip implementa sp_NC_ITEM_EQUIP_REQ (0x300F, VA 0x0052B8D0) y gds_NC_ITEMDB_EQUIPSUC_ACK (VA 0x0052CBA0):
func (h *Handler) handleItemEquip(client *network.Client, pkt *protocol.Packet) {
	player, ok := h.getPlayer(client)
	if !ok || player == nil || player.Char == nil || h.charRepo == nil {
		return
	}

	invenSlot, err := pkt.Reader.ReadByte()
	if err != nil {
		return
	}

	sendEquipErr := func(code uint16) {
		ack := protocol.NewPacketWriter(protocol.PROTO_NC_ITEM_EQUIP_ACK)
		ack.WriteUint16(code)
		_ = client.SendPacket(ack)
	}

	// 0x0052B952..0x0052B998: bitmask 0x46 -> 0x0282
	if !checkItemStateMask(player, 0x46) || player.ActiveTrade != nil || player.ActiveBooth != nil {
		sendEquipErr(0x0282)
		return
	}
	// 0x0052B9B7..0x0052BA18: invenSlot < ItemInventory::vtable[+8]() (192) -> 0x0283
	if int16(invenSlot) >= bagPhysicalMaxSlots(9) {
		sendEquipErr(0x0283)
		return
	}
	// 0x0052BC0D..0x0052BC2B: equip-in-progress lock -> 0x0292
	if player.EquipInProgress {
		sendEquipErr(0x0292)
		return
	}

	// 0x0052BADF..0x0052BB17: celda vacía -> 0x0284
	srcItem := h.findItemAt(player.Char.ID, 9, int16(invenSlot))
	if srcItem == nil {
		sendEquipErr(0x0284)
		return
	}

	// 0x0052BB9E..0x0052BBBE: eec_EquipLocation == 0 (no equipable) -> 0x0283
	if h.itemStore == nil {
		sendEquipErr(0x0283)
		return
	}
	info, ok := h.itemStore.GetItemInfo(srcItem.ItemID)
	if !ok || info == nil || info.Equip == 0 || info.Equip == 255 {
		sendEquipErr(0x0283)
		return
	}

	h.equipItemToSlot(player, srcItem, invenSlot, byte(info.Equip))
}

// handleItemRingEquip implementa sp_NC_ITEM_RINGEQUIP_REQ (0x3010, VA 0x0052C5B0):
func (h *Handler) handleItemRingEquip(client *network.Client, pkt *protocol.Packet) {
	player, ok := h.getPlayer(client)
	if !ok || player == nil || player.Char == nil || h.charRepo == nil {
		return
	}

	invenSlot, err := pkt.Reader.ReadByte()
	if err != nil {
		return
	}
	ringSlot, err := pkt.Reader.ReadByte()
	if err != nil {
		return
	}

	sendEquipErr := func(code uint16) {
		ack := protocol.NewPacketWriter(protocol.PROTO_NC_ITEM_EQUIP_ACK)
		ack.WriteUint16(code)
		_ = client.SendPacket(ack)
	}

	// 0x0052C629..0x0052C66F: bitmask 0x46 -> 0x0282
	if !checkItemStateMask(player, 0x46) || player.ActiveTrade != nil || player.ActiveBooth != nil {
		sendEquipErr(0x0282)
		return
	}
	// 0x0052C698..0x0052C6ED: bounds & slot anillo -> 0x0283
	if int16(invenSlot) >= bagPhysicalMaxSlots(9) || (ringSlot != 0x0F && ringSlot != 0x10) {
		sendEquipErr(0x0283)
		return
	}
	// 0x0052C71D..0x0052C72B: equip-in-progress lock -> 0x0292
	if player.EquipInProgress {
		sendEquipErr(0x0292)
		return
	}

	// 0x0052C7AE..0x0052C7DD: celda vacía -> 0x0284
	srcItem := h.findItemAt(player.Char.ID, 9, int16(invenSlot))
	if srcItem == nil {
		sendEquipErr(0x0284)
		return
	}

	// 0x0052C8A2..0x0052C8E9: validar que el ítem sea un anillo (Equip 0x0F o 0x10) -> 0x0283
	if h.itemStore == nil {
		sendEquipErr(0x0283)
		return
	}
	info, ok := h.itemStore.GetItemInfo(srcItem.ItemID)
	if !ok || info == nil || (info.Equip != 0x0F && info.Equip != 0x10) {
		sendEquipErr(0x0283)
		return
	}

	h.equipItemToSlot(player, srcItem, invenSlot, ringSlot)
}

func (h *Handler) equipItemToSlot(player *ZonePlayer, srcItem *database.Item, invenSlot byte, equipSlot byte) {
	client := player.Client
	player.EquipInProgress = true
	defer func() { player.EquipInProgress = false }()

	if !h.canEquipItem(player, srcItem) {
		ack := protocol.NewPacketWriter(protocol.PROTO_NC_ITEM_EQUIP_ACK)
		ack.WriteUint16(0x0285) // Restricción de clase o nivel en Zone.exe (0x0285)
		_ = client.SendPacket(ack)
		return
	}

	// Validación de compatibilidad de Weapon Costume (13/43/42/11/29/44) contra arma/escudo real equipado:
	// Zone.exe @ 0x0052BC68 retorna 0x0293 cuando la skin de arma/escudo es incompatible con el arma equipada.
	if h.itemStore != nil {
		if srcInfo, ok := h.itemStore.GetItemInfo(srcItem.ItemID); ok && srcInfo != nil {
			if !h.isWeaponCostumeCompatible(player, equipSlot, srcInfo) {
				ack := protocol.NewPacketWriter(protocol.PROTO_NC_ITEM_EQUIP_ACK)
				ack.WriteUint16(0x0293)
				_ = client.SendPacket(ack)
				return
			}
		}
	}

	// 0x0052BC68..0x0052BFF1: conflictos de 2H / offhand y trajes de cuerpo completo <-> pantalones/botas
	// (eec_ConflictWithNewEquip -> 0x028E si no hay slots libres suficientes en inventario)
	type equipConflict struct {
		slot byte
		item *database.Item
	}
	var conflicts []equipConflict
	addConflict := func(slot byte) {
		if slot == equipSlot {
			return
		}
		for _, c := range conflicts {
			if c.slot == slot {
				return
			}
		}
		if it := h.findItemAt(player.Char.ID, 8, int16(slot)); it != nil {
			conflicts = append(conflicts, equipConflict{slot: slot, item: it})
		}
	}

	if h.itemStore != nil {
		if srcInfo, ok := h.itemStore.GetItemInfo(srcItem.ItemID); ok && srcInfo != nil {
			if equipSlot == Slot_Weapon && srcInfo.TwoHand {
				addConflict(Slot_Weapon2)
			} else if equipSlot == Slot_Weapon2 {
				if mainW := h.findItemAt(player.Char.ID, 8, int16(Slot_Weapon)); mainW != nil {
					if mInfo, mok := h.itemStore.GetItemInfo(mainW.ItemID); mok && mInfo != nil && mInfo.TwoHand {
						addConflict(Slot_Weapon)
					}
				}
			}

			// Si se cambia el arma principal en Slot_Weapon (12), desequipar skins de arma incompatibles (13 / 43)
			if equipSlot == Slot_Weapon {
				for _, skinSlot := range []byte{Slot_CostumeWeapon, Slot_VanityWeapon} {
					if skinIt := h.findItemAt(player.Char.ID, 8, int16(skinSlot)); skinIt != nil {
						if skinInfo, sok := h.itemStore.GetItemInfo(skinIt.ItemID); sok && skinInfo != nil {
							if (skinInfo.WeaponType > 0 && skinInfo.WeaponType != srcInfo.WeaponType) || skinInfo.TwoHand != srcInfo.TwoHand {
								addConflict(skinSlot)
							}
						}
					}
				}
			}

			// Exclusión mutua de disfraces de cuerpo completo (ItemViewEquipTypeInfo.shn: CosArmor/CosPants/CosBoots):
			// - Grupo Overlay/Style: Slot_VanityArmor (35) <-> Slot_VanityPants (36) + Slot_VanityBoots (37)
			// - Grupo Clásico:       Slot_CostumeArmor (8) <-> Slot_CostumePants (20) + Slot_CostumeBoots (22)
			checkFullBodyGroup := func(armorSlot, pantsSlot, bootsSlot byte) {
				if equipSlot != armorSlot && equipSlot != pantsSlot && equipSlot != bootsSlot {
					return
				}
				srcA, srcP, srcB := h.getCostumeViewCoverage(srcItem.ItemID)
				if equipSlot == armorSlot {
					if srcP {
						addConflict(pantsSlot)
					}
					if srcB {
						addConflict(bootsSlot)
					}
				} else if equipSlot == pantsSlot {
					if armIt := h.findItemAt(player.Char.ID, 8, int16(armorSlot)); armIt != nil {
						if _, aP, _ := h.getCostumeViewCoverage(armIt.ItemID); aP {
							addConflict(armorSlot)
						}
					}
					if srcB {
						addConflict(bootsSlot)
					}
				} else if equipSlot == bootsSlot {
					if armIt := h.findItemAt(player.Char.ID, 8, int16(armorSlot)); armIt != nil {
						if _, _, aB := h.getCostumeViewCoverage(armIt.ItemID); aB {
							addConflict(armorSlot)
						}
					}
					if pantIt := h.findItemAt(player.Char.ID, 8, int16(pantsSlot)); pantIt != nil {
						if _, _, pB := h.getCostumeViewCoverage(pantIt.ItemID); pB {
							addConflict(pantsSlot)
						}
					}
					_ = srcA
				}
			}
			checkFullBodyGroup(Slot_VanityArmor, Slot_VanityPants, Slot_VanityBoots)
			checkFullBodyGroup(Slot_CostumeArmor, Slot_CostumePants, Slot_CostumeBoots)

			// Matriz oficial completa de conflictos de ItemServerEquipTypeInfo.shn (ISET_Index):
			// Cubre máscaras que tapan ojos+boca+cabeza (ISET 29/30), minimons dobles (ISET 3),
			// armas 2H que bloquean offhand/escudos (ISET 22/23/28), sets clásicos, etc.
			isRingPair := func(a, b byte) bool {
				return (a == Slot_Ring && b == Slot_Ring2) || (a == Slot_Ring2 && b == Slot_Ring)
			}
			srcOccupied := h.getServerEquipOccupiedSlots(srcItem.ItemID, IsVanitySlot(equipSlot))
			for _, occSlot := range srcOccupied {
				if occSlot == equipSlot || isRingPair(equipSlot, occSlot) {
					continue
				}
				addConflict(occSlot)
			}
			if allEq, err := h.charRepo.GetCharacterItems(player.Char.ID); err == nil {
				for _, eqIt := range allEq {
					if eqIt == nil || eqIt.StorageType != 8 {
						continue
					}
					eqSlot := byte(eqIt.Storage)
					if eqSlot == equipSlot || isRingPair(equipSlot, eqSlot) {
						continue
					}
					if IsVanitySlot(eqSlot) != IsVanitySlot(equipSlot) {
						continue
					}
					for _, occSlot := range h.getServerEquipOccupiedSlots(eqIt.ItemID, IsVanitySlot(eqSlot)) {
						if occSlot == equipSlot {
							addConflict(eqSlot)
							break
						}
					}
				}
			}
		}
	}

	var conflictFreeSlots []int16
	if len(conflicts) > 0 {
		freeSlots, hasFree := h.findFreeInvenSlotsExcluding(player.Char.ID, int16(invenSlot), len(conflicts))
		if !hasFree {
			ack := protocol.NewPacketWriter(protocol.PROTO_NC_ITEM_EQUIP_ACK)
			ack.WriteUint16(0x028E) // Sin espacio para desequipar slot(s) conflictivo(s) (0x0052BFDE)
			_ = client.SendPacket(ack)
			return
		}
		conflictFreeSlots = freeSlots
	}

	// 0x0052BBC4 / 0x0052C2E3: Bind-on-Equip (IA_IsDataPutOnBelonged)
	if h.getBelongRule(srcItem.ItemID).PutOnBelonged && h.charRepo != nil {
		_ = h.charRepo.SetItemOption(srcItem.ItemKey, iotIsPutOnBelonged, 1)
	}
	// Fiesta.bin.asm 0x0051dd02..0x0051dd21: activar contador de ítems temporales Charged (ItemGradeType==4) al primer equip
	h.activateTimedItemIfNeeded(srcItem)

	dstEquip := h.findItemAt(player.Char.ID, 8, int16(equipSlot))
	invenLoc := (uint16(9) << 10) | (uint16(invenSlot) & 0x03FF)
	equipLoc := (uint16(8) << 10) | (uint16(equipSlot) & 0x03FF)

	for i, c := range conflicts {
		fs := conflictFreeSlots[i]
		_ = h.charRepo.SetItemStorage(c.item.ItemKey, 9, fs)
		c.item.StorageType = 9
		c.item.Storage = fs
		h.sendCellChange(client, 8, int16(c.slot), nil, 0xFFFF)
		h.sendCellChange(client, 9, fs, c.item, 0xFFFF)
	}

	if dstEquip == nil {
		_ = h.charRepo.SetItemStorage(srcItem.ItemKey, 8, int16(equipSlot))
		srcItem.StorageType = 8
		srcItem.Storage = int16(equipSlot)

		h.sendCellChange(client, 9, int16(invenSlot), nil, 0xFFFF)
		h.sendCellChange(client, 8, int16(equipSlot), srcItem, 0xFFFF)
	} else {
		_ = h.charRepo.ExchangeItemStorage(srcItem.ItemKey, 8, int16(equipSlot), dstEquip.ItemKey, 9, int16(invenSlot))
		srcItem.StorageType = 8
		srcItem.Storage = int16(equipSlot)
		dstEquip.StorageType = 9
		dstEquip.Storage = int16(invenSlot)

		h.sendCellChange(client, 8, int16(equipSlot), srcItem, invenLoc)
		h.sendCellChange(client, 9, int16(invenSlot), dstEquip, equipLoc)
	}

	// 0x0052C502..0x0052C55E: al reemplazar minimon en 0x19/0x1C desactivar AutoPick si corresponde
	if equipSlot == 0x19 || equipSlot == 0x1C {
		player.IsAutoPick = false
	}

	var upgrade byte
	if opts, err := h.charRepo.GetItemOptions(srcItem.ItemKey); err == nil {
		if upg, ok := opts[iotUpgradeGrade]; ok && upg > 0 {
			upgrade = byte(upg)
		}
	}

	// gds_NC_ITEMDB_EQUIPSUC_ACK (0x0052CC97..0x0052CD1A):
	// primero envía PROTO_NC_ITEM_EQUIP_ACK (0x3011, 0x0281), luego recalcula stats y difunde apariencia.
	ack := protocol.NewPacketWriter(protocol.PROTO_NC_ITEM_EQUIP_ACK)
	ack.WriteUint16(0x0281)
	_ = client.SendPacket(ack)

	h.syncPlayerEquipsAndStats(player)
	for _, c := range conflicts {
		h.broadcastUnequipAppearance(player, c.slot)
	}
	h.broadcastEquipAppearance(player, equipSlot, srcItem.ItemID, upgrade)
}

func (h *Handler) isWeaponCostumeCompatible(player *ZonePlayer, equipSlot byte, srcInfo *item.ItemInfo) bool {
	if player == nil || player.Char == nil || srcInfo == nil || h.itemStore == nil {
		return true
	}
	switch equipSlot {
	case Slot_CostumeWeapon, Slot_VanityWeapon:
		mainW := h.findItemAt(player.Char.ID, 8, int16(Slot_Weapon))
		if mainW == nil {
			return false
		}
		mInfo, ok := h.itemStore.GetItemInfo(mainW.ItemID)
		if !ok || mInfo == nil {
			return false
		}
		if srcInfo.WeaponType > 0 && mInfo.WeaponType != srcInfo.WeaponType {
			return false
		}
		if srcInfo.TwoHand != mInfo.TwoHand {
			return false
		}
		return true
	case Slot_CostumeShield, Slot_VanityBow, Slot_AccShield, Slot_VanityShield:
		offW := h.findItemAt(player.Char.ID, 8, int16(Slot_Weapon2))
		if offW == nil {
			return false
		}
		oInfo, ok := h.itemStore.GetItemInfo(offW.ItemID)
		if !ok || oInfo == nil {
			return false
		}
		if srcInfo.WeaponType > 0 && oInfo.WeaponType != srcInfo.WeaponType {
			return false
		}
		return true
	default:
		return true
	}
}

func (h *Handler) getCostumeViewCoverage(itemID uint16) (armor, pants, boots bool) {
	if h.dataStore == nil {
		return false, false, false
	}
	viewFile := h.dataStore.GetSHN("ItemViewInfo")
	typeFile := h.dataStore.GetSHN("ItemViewEquipTypeInfo")
	if viewFile == nil || typeFile == nil {
		return false, false, false
	}
	var inxName string
	if h.itemStore != nil {
		if info, ok := h.itemStore.GetItemInfo(itemID); ok && info != nil {
			inxName = info.InxName
		}
	}
	var ivetIdx int = -1
	for i := range viewFile.Rows {
		row := &viewFile.Rows[i]
		if row.GetUint16("ID") == itemID || (inxName != "" && strings.EqualFold(strings.TrimSpace(row.GetString("InxName")), inxName)) {
			ivetIdx = int(row.GetUint32("IVET_Index"))
			break
		}
	}
	if ivetIdx < 0 || ivetIdx >= len(typeFile.Rows) {
		return false, false, false
	}
	trow := &typeFile.Rows[ivetIdx]
	return trow.GetByte("CosArmor") != 0, trow.GetByte("CosPants") != 0, trow.GetByte("CosBoots") != 0
}

// isetColumnSlot mapea las 25 columnas oficiales de ItemServerEquipTypeInfo.shn a sus slots Box 8.
var isetColumnSlot = []struct {
	col  string
	slot byte
}{
	{"Equ_Neckles", Slot_Necklace},
	{"Equ_Head", Slot_Helm},
	{"Equ_Ear", Slot_Earings},
	{"Equ_RightHand", Slot_Weapon},
	{"Equ_Body", Slot_Armor},
	{"Equ_LeftHand", Slot_Weapon2},
	{"Equ_RingA", Slot_Ring},
	{"Equ_Pant", Slot_Pants},
	{"Equ_RingB", Slot_Ring2},
	{"Equ_Boot", Slot_Boots},
	{"Equ_AccBoot", Slot_CostumeBoots},
	{"Equ_AccPant", Slot_CostumePants},
	{"Equ_AccBody", Slot_CostumeArmor},
	{"Equ_AccMouth", Slot_Mask},
	{"Equ_AccEye", Slot_Glasses},
	{"Equ_AccHead", Slot_Hat},
	{"Equ_AccLeftHand", Slot_CostumeShield},
	{"Equ_AccRightHand", Slot_CostumeWeapon},
	{"Equ_AccBack", Slot_Wing},
	{"Equ_CosEff", Slot_CosEffect},
	{"Equ_AccHip", Slot_Tail},
	{"Equ_MiniMon", Slot_Minimon1},
	{"Equ_MiniMon_R", Slot_Pet},
	{"Equ_AccShield", Slot_AccShield},
	{"Equ_Bracelet", 14},
}

// getServerEquipOccupiedSlots resuelve los slots ocupados por un ítem según ItemInfoServer.shn -> ItemServerEquipTypeInfo.shn.
// Si forOverlay es true, proyecta los slots cosméticos clásicos al espacio Overlay (31..44).
func (h *Handler) getServerEquipOccupiedSlots(itemID uint16, forOverlay bool) []byte {
	if h.dataStore == nil {
		return nil
	}
	iisFile := h.dataStore.GetSHN("ItemInfoServer")
	isetFile := h.dataStore.GetSHN("ItemServerEquipTypeInfo")
	if iisFile == nil || isetFile == nil {
		return nil
	}
	var inxName string
	if h.itemStore != nil {
		if info, ok := h.itemStore.GetItemInfo(itemID); ok && info != nil {
			inxName = info.InxName
		}
	}
	var isetIdx uint32
	found := false
	for i := range iisFile.Rows {
		row := &iisFile.Rows[i]
		if row.GetUint16("ID") == itemID || (inxName != "" && strings.EqualFold(strings.TrimSpace(row.GetString("InxName")), inxName)) {
			isetIdx = row.GetUint32("ISET_Index")
			found = true
			break
		}
	}
	if !found || isetIdx == 0 {
		return nil
	}
	for i := range isetFile.Rows {
		row := &isetFile.Rows[i]
		if row.GetUint32("ISET_Index") != isetIdx {
			continue
		}
		var slots []byte
		for _, m := range isetColumnSlot {
			if row.GetByte(m.col) != 0 {
				if forOverlay {
					if ovr := ClassicToVanitySlot(m.slot); ovr != 0 {
						slots = append(slots, ovr)
					}
				} else {
					slots = append(slots, m.slot)
				}
			}
		}
		return slots
	}
	return nil
}

func (h *Handler) findFreeInvenSlotsExcluding(charID int, excludeSlot int16, needed int) ([]int16, bool) {
	if needed <= 0 {
		return nil, true
	}
	if h.charRepo == nil {
		return nil, false
	}
	items, err := h.charRepo.GetCharacterItems(charID)
	if err != nil {
		return nil, false
	}
	maxSlots := h.charBagMaxSlots(charID, 9)
	used := make([]bool, maxSlots)
	for _, it := range items {
		if it != nil && it.StorageType == 9 && it.Storage >= 0 && it.Storage < maxSlots {
			used[it.Storage] = true
		}
	}
	var free []int16
	for s := int16(0); s < maxSlots && len(free) < needed; s++ {
		if s == excludeSlot || used[s] {
			continue
		}
		free = append(free, s)
	}
	return free, len(free) == needed
}

func (h *Handler) canEquipItem(player *ZonePlayer, it *database.Item) bool {
	if player == nil || player.Char == nil || it == nil {
		return false
	}
	if h.itemStore == nil {
		if player.Client != nil {
			log.Printf("[Zone][%s] cannot validate equipment item %d: official item data is not loaded",
				player.Client.RemoteAddr(), it.ItemID)
		}
		return false
	}
	info, ok := h.itemStore.GetItemInfo(it.ItemID)
	if !ok || info == nil {
		return false
	}
	// sp_NC_ITEM_EQUIP_REQ (0x0052BB6B..0x0052BB9C): iac_FindOption(item, 0x0D) reduce DemandLv
	effDemand := info.DemandLv
	if h.charRepo != nil && it.ItemKey > 0 {
		if opts, err := h.charRepo.GetItemOptions(it.ItemKey); err == nil {
			var lvlRed uint32
			if v, ok := opts[0x0D]; ok && v > 0 {
				lvlRed = uint32(v)
			}
			for slotIdx := int16(0); slotIdx < 8; slotIdx++ {
				if packed, ok := opts[iotRandomOptSlotBase+slotIdx]; ok && packed > 0 {
					if uint8((packed>>16)&0xFF) == 0x0D {
						lvlRed += uint32(packed & 0xFFFF)
					}
				}
			}
			if lvlRed < effDemand {
				effDemand -= lvlRed
			} else {
				effDemand = 0
			}
		}
	}
	if uint32(player.Char.Level) < effDemand {
		return false
	}
	if h.isItemExpired(it) {
		return false
	}
	allowed, known := h.itemStore.CanUseItemByClassID(it.ItemID, player.Char.Job)
	return known && allowed
}

// sortInventoryItems implementa el orden exacto de so_ply_ArrangeInven (0x005635DC..0x00563740):
// 1) SortOrder asc, 2) sp_ArrangeInven_nClassifyGrade(Grade) asc, 3) DemandLv DESC (~uint16), 4) ItemID asc.
func sortInventoryItems(items []*database.Item, store *item.Store) {
	sort.SliceStable(items, func(i, j int) bool {
		leftOrder, leftGrade, leftLv, leftID := int(^uint(0)>>1), uint8(7), uint32(0), items[i].ItemID
		rightOrder, rightGrade, rightLv, rightID := int(^uint(0)>>1), uint8(7), uint32(0), items[j].ItemID
		if store != nil {
			if info, ok := store.GetItemInfo(items[i].ItemID); ok && info != nil {
				if info.SortOrder >= 0 {
					leftOrder = info.SortOrder
				}
				leftGrade = classifyArrangeGrade(info.Grade)
				leftLv = info.DemandLv
			}
			if info, ok := store.GetItemInfo(items[j].ItemID); ok && info != nil {
				if info.SortOrder >= 0 {
					rightOrder = info.SortOrder
				}
				rightGrade = classifyArrangeGrade(info.Grade)
				rightLv = info.DemandLv
			}
		}
		if leftOrder != rightOrder {
			return leftOrder < rightOrder
		}
		if leftGrade != rightGrade {
			return leftGrade < rightGrade
		}
		if leftLv != rightLv {
			return leftLv > rightLv // ~uint16(DemandLv) -> descendente (0x00563669)
		}
		if leftID != rightID {
			return leftID < rightID
		}
		return items[i].Storage < items[j].Storage
	})
}

// handleItemUnequip implementa sp_NC_ITEM_UNEQUIP_REQ (0x3012, VA 0x0053A990) y gds_NC_ITEMDB_UNEQUIPSUC_ACK (VA 0x0053B0A0):
func (h *Handler) handleItemUnequip(client *network.Client, pkt *protocol.Packet) {
	player, ok := h.getPlayer(client)
	if !ok || player == nil || player.Char == nil || h.charRepo == nil {
		return
	}

	equipSlot, err := pkt.Reader.ReadByte()
	if err != nil {
		return
	}
	invenSlot, err := pkt.Reader.ReadByte()
	if err != nil {
		return
	}

	sendUnequipErr := func(code uint16) {
		ack := protocol.NewPacketWriter(protocol.PROTO_NC_ITEM_UNEQUIP_ACK)
		ack.WriteUint16(code)
		_ = client.SendPacket(ack)
	}

	// 0x0053AA15..0x0053AB30: bitmask 0x46 y bounds -> 0x02C2
	if !checkItemStateMask(player, 0x46) || player.ActiveTrade != nil || player.ActiveBooth != nil {
		sendUnequipErr(0x02C2)
		return
	}
	if int16(equipSlot) >= bagMaxSlots(8) || int16(invenSlot) >= playerBagMaxSlots(player, 9) {
		sendUnequipErr(0x02C2)
		return
	}

	// 0x0053ABEE..0x0053AC2E: slot de equipo vacío -> 0x02C4
	srcEquip := h.findItemAt(player.Char.ID, 8, int16(equipSlot))
	if srcEquip == nil {
		sendUnequipErr(0x02C4)
		return
	}

	// 0x0053AC35..0x0053AC4F: destino ocupado -> rechazar estrictamente con 0x02C4
	targetSlot := int16(invenSlot)
	if h.findItemAt(player.Char.ID, 9, targetSlot) != nil {
		sendUnequipErr(0x02C4)
		return
	}

	_ = h.charRepo.SetItemStorage(srcEquip.ItemKey, 9, targetSlot)
	srcEquip.StorageType = 9
	srcEquip.Storage = targetSlot

	h.sendCellChange(client, 9, targetSlot, srcEquip, 0xFFFF)
	h.sendCellChange(client, 8, int16(equipSlot), nil, 0xFFFF)

	// 0x0053B1B3..0x0053B1DC: desactivar minimon AutoPick si ya no quedan minimons en 0x19/0x1C
	if equipSlot == 0x19 || equipSlot == 0x1C {
		if h.findItemAt(player.Char.ID, 8, 0x19) == nil && h.findItemAt(player.Char.ID, 8, 0x1C) == nil {
			player.IsAutoPick = false
		}
	}

	ack := protocol.NewPacketWriter(protocol.PROTO_NC_ITEM_EQUIP_ACK)
	ack.WriteUint16(0x0281)
	_ = client.SendPacket(ack)

	h.syncPlayerEquipsAndStats(player)
	h.broadcastUnequipAppearance(player, equipSlot)
}

// handleItemDrop implementa sp_NC_ITEM_DROP_REQ (0x3007, VA 0x00529F50) e id_Drop (VA 0x0048DC90):
func (h *Handler) handleItemDrop(client *network.Client, pkt *protocol.Packet) {
	player, ok := h.getPlayer(client)
	if !ok || player == nil || player.Char == nil || player.CurrentMap == nil || h.charRepo == nil {
		return
	}

	slotLoc, err := pkt.Reader.ReadUint16()
	if err != nil {
		return
	}
	box := uint8(slotLoc >> 10)
	slot := int16(slotLoc & 0x03FF)

	dropLot, err := pkt.Reader.ReadUint32()
	if err != nil {
		return
	}
	dropX, err := pkt.Reader.ReadInt32()
	if err != nil {
		dropX = int32(player.Char.XPos)
	}
	dropY, err := pkt.Reader.ReadInt32()
	if err != nil {
		dropY = int32(player.Char.YPos)
	}

	sendDropErr := func(code uint16) {
		ack := protocol.NewPacketWriter(protocol.PROTO_NC_ITEM_DROP_ACK)
		ack.WriteUint16(code)
		_ = client.SendPacket(ack)
	}

	// 0x00529FC9..0x0052A00F: bitmask 0x46 -> 0x0302
	if !checkItemStateMask(player, 0x46) {
		sendDropErr(0x0302)
		return
	}
	// 0x0052A016..0x0052A118: MiniHouse o mapa sin permiso CanDrop -> 0x030E
	if player.InsideMiniHouseOwner != 0 || !CanMapDrop(player.CurrentMap) {
		sendDropErr(0x030E)
		return
	}
	// 0x0052A031..0x0052A03A / 0x0052A3AB: trade activo -> PROTO_NC_ITEM_RELOC_ACK (0x300C) con 0x0242
	if player.ActiveTrade != nil {
		relocAck := protocol.NewPacketWriter(protocol.PROTO_NC_ITEM_RELOC_ACK)
		relocAck.WriteUint16(0x0242)
		_ = client.SendPacket(relocAck)
		return
	}
	// 0x0052A11D..0x0052A132: cooldown de uso de ítem [esi+0x1D84] -> 0x0302
	if !player.ItemUseEndAt.IsZero() && time.Now().Before(player.ItemUseEndAt) {
		sendDropErr(0x0302)
		return
	}
	// 0x0052A137..0x0052A174: booth activo -> 0x030F
	if player.ActiveBooth != nil {
		sendDropErr(0x030F)
		return
	}
	// 0x0052A3F4 / 0x0052A37F: cajas válidas {3,8,9,13,14,16}, inválida -> 0x0303
	if !isDropAllowedBox(box) || slot < 0 || slot >= bagPhysicalMaxSlots(box) {
		sendDropErr(0x0303)
		return
	}

	srcItem := h.findItemAt(player.Char.ID, box, slot)
	if srcItem == nil {
		sendDropErr(0x0303)
		return
	}

	// 0x0052A274: iba_Judge (NoDrop / bound / mascota invocada) -> 0x030D
	if h.getBelongRule(srcItem.ItemID).NoDrop || h.isItemBound(srcItem) || h.IsPetItemSummoned(player, srcItem.ItemKey) {
		sendDropErr(0x030D)
		return
	}

	curLot := uint32(srcItem.Flags)
	if curLot == 0 {
		curLot = 1
	}
	// 0x0052A288..0x0052A29C: Zone.exe rechaza drop parcial (curLot > dropLot -> 0x0303)
	if dropLot != 0 && curLot > dropLot {
		sendDropErr(0x0303)
		return
	}

	var dropOpts []item.ItemStatOption
	var savedOpts map[int16]int64
	var dropUpgrade byte
	if opts, optErr := h.charRepo.GetItemOptions(srcItem.ItemKey); optErr == nil && len(opts) > 0 {
		savedOpts = make(map[int16]int64, len(opts))
		for k, v := range opts {
			savedOpts[k] = v
		}
		if upg, ok := opts[iotUpgradeGrade]; ok && upg > 0 {
			dropUpgrade = byte(upg)
		}
		iac := NewItemAttributeFromDB(srcItem, opts, h.itemStore)
		dropOpts = append(dropOpts, iac.StatOptions...)
	}

	actualDrop := curLot
	remFlags := int(actualDrop)
	_ = h.charRepo.DeleteItem(srcItem.ItemKey)
	h.sendCellChange(client, box, slot, nil, 0xFFFF)
	if box == 8 {
		h.syncPlayerEquipsAndStats(player)
		h.broadcastUnequipAppearance(player, byte(slot))
	}

	di := player.CurrentMap.SpawnDroppedItem(srcItem.ItemID, actualDrop, remFlags, dropX, dropY, player.MapObjectID, player.Char.ID)
	if di != nil {
		if len(dropOpts) > 0 {
			di.StatOptions = dropOpts
		}
		if len(savedOpts) > 0 {
			di.SavedOptions = savedOpts
		}
		di.UpgradeLevel = dropUpgrade
		if h.itemStore != nil {
			if info, ok := h.itemStore.GetItemInfo(srcItem.ItemID); ok && info != nil && info.VanishMs > 0 {
				di.DespawnAfter = time.Duration(info.VanishMs) * time.Millisecond
			}
		}
	}

	sendDropErr(0x0301)
}

// handleItemPick implementa sp_NC_ITEM_PICK_REQ (0x3009, VA 0x00530A50), so_ply_PickupItem (VA 0x0052FAF0),
// so_ply_itempickresult (VA 0x005308D0) y sp_Send_NC_ITEM_SOMEONEPICK_CMD (VA 0x0052F0E0):
func (h *Handler) handleItemPick(client *network.Client, pkt *protocol.Packet) {
	player, ok := h.getPlayer(client)
	if !ok || player == nil || player.Char == nil || player.CurrentMap == nil || h.charRepo == nil {
		return
	}

	itemHandle, err := pkt.Reader.ReadUint16()
	if err != nil {
		return
	}

	// so_ply_itempickresult (0x005308D0): en errores != 0x034B pasa 0xFFFF como itemhandle
	sendPickErr := func(code uint16) {
		ack := protocol.NewPacketWriter(protocol.PROTO_NC_ITEM_PICK_ACK)
		ack.WriteUint16(0xFFFF)
		ack.WriteUint32(0)
		ack.WriteUint16(code)
		if code == 0x034B {
			ack.WriteUint16(itemHandle)
		} else {
			ack.WriteUint16(0xFFFF)
		}
		_ = client.SendPacket(ack)
	}

	// 0x00530AC9..0x00530B10: bitmask 0x46 -> 0x0342
	if !checkItemStateMask(player, 0x46) || player.ActiveTrade != nil || player.ActiveBooth != nil {
		sendPickErr(0x0342)
		return
	}

	ent := player.CurrentMap.GetEntity(itemHandle)
	pre, ok := ent.(*ZoneDroppedItem)
	if !ok || pre == nil {
		sendPickErr(0x034B)
		return
	}

	dx := int64(player.Char.XPos) - int64(pre.X)
	dy := int64(player.Char.YPos) - int64(pre.Y)
	if dx*dx+dy*dy >= 0x3D09 { // 125^2 en so_DistanceSquar (VA 0x530C31)
		sendPickErr(0x0344)
		return
	}

	// Verificar propiedad temporal del drop antes de consumirlo del suelo (Zone.exe so_drpitm_CanLooting @ 0x0052A4E0)
	if !pre.CanPlayerLoot(player, time.Now()) {
		sendPickErr(0x0345) // Ownership locked (ii_PickAll push 0x345)
		return
	}

	var mergeTarget *database.Item
	var freeSlot int16
	if !pre.IsCenDrop {
		dropLot := uint64(pre.Lot)
		if dropLot == 0 {
			dropLot = 1
		}
		if h.dataStore != nil && h.dataStore.KQItemBox != nil {
			owned := h.sp_GetItemInvenLot(player, pre.ItemID)
			if !h.dataStore.KQItemBox.kqidb_CanPickUp(pre.ItemID, owned+dropLot) {
				sendPickErr(kqErrPickupLimit)
				return
			}
		}

		// ii_PickMerge (0x0052FCA8..0x0052FE68): buscar stack compatible en Box 9 antes de pedir slot libre
		maxLot := uint32(1)
		if h.itemStore != nil {
			if info, ok := h.itemStore.GetItemInfo(pre.ItemID); ok && info != nil && info.MaxLot > 1 {
				maxLot = info.MaxLot
			}
		}
		if maxLot > 1 {
			if existingItems, err := h.charRepo.GetCharacterItems(player.Char.ID); err == nil {
				for _, it := range existingItems {
					if it != nil && it.StorageType == 9 && it.ItemID == pre.ItemID {
						exLot := uint32(it.Flags)
						if exLot == 0 {
							exLot = 1
						}
						if exLot+uint32(dropLot) <= maxLot {
							mergeTarget = it
							break
						}
					}
				}
			}
		}
		if mergeTarget == nil {
			var hasFree bool
			freeSlot, hasFree = h.findFreeInvenSlot(player.Char.ID)
			if !hasFree {
				sendPickErr(0x0346)
				return
			}
		}
	}

	dropped, found := player.CurrentMap.ConsumeDroppedItem(itemHandle, player.MapObjectID)
	if !found || dropped == nil {
		sendPickErr(0x034B)
		return
	}

	delSelf := protocol.NewPacketWriter(protocol.PROTO_NC_MAP_LOGOUT_CMD)
	delSelf.WriteUint16(itemHandle)
	_ = client.SendPacket(delSelf)

	lot := int(dropped.Lot)
	if lot <= 0 {
		lot = 1
	}

	if dropped.IsCenDrop {
		h.distributePickedCen(player.CurrentMap, player, int64(lot))

		// so_ply_PickupMoney (0x0052FE80..0x0052FF8A): emite 0x3014 (sin 0x300A)
		h.broadcastSomeonePick(player, dropped.ItemID, uint32(lot))
		return
	}

	if mergeTarget != nil {
		exLot := uint32(mergeTarget.Flags)
		if exLot == 0 {
			exLot = 1
		}
		mergeTarget.Flags = int32(exLot + uint32(lot))
		_ = h.charRepo.UpdateItemFlags(mergeTarget.ItemKey, int(mergeTarget.Flags))
		h.sendCellChange(client, 9, mergeTarget.Storage, mergeTarget, 0xFFFF)
	} else {
		newItem := &database.Item{StorageType: 9, Owner: player.Char.ID, Storage: int16(freeSlot), ItemID: dropped.ItemID, Flags: int32(lot)}
		err = h.charRepo.CreateItem(newItem)
		if err != nil {
			return
		}
		h.persistPickedDropOptions(newItem, dropped)
		h.sendCellChangeFull(client, 9, freeSlot, newItem, 0xFFFF)
	}

	h.broadcastSomeonePick(player, dropped.ItemID, uint32(lot))

	ack := protocol.NewPacketWriter(protocol.PROTO_NC_ITEM_PICK_ACK)
	ack.WriteUint16(dropped.ItemID)
	ack.WriteUint32(dropped.Lot)
	ack.WriteUint16(0x0341)
	ack.WriteUint16(itemHandle)
	_ = client.SendPacket(ack)
}

// handleItemUse implementa sp_NC_ITEM_USE_REQ (0x3015, VA 0x005416B0), sp_ItemUseReq_Equip (VA 0x005415D0),
// sp_ItemUseReq_Inven (VA 0x0053F5E0), smo_ply_ItemUse (VA 0x0053FD10) y so_ply_ItemEffect (VA 0x0059C730):
func (h *Handler) handleItemUse(client *network.Client, pkt *protocol.Packet) {
	player, ok := h.getPlayer(client)
	if !ok || player == nil || player.Char == nil || h.charRepo == nil {
		return
	}

	slot, err := pkt.Reader.ReadByte()
	if err != nil {
		return
	}
	invenType, err := pkt.Reader.ReadByte()
	if err != nil {
		return
	}

	sendUseErr := func(code uint16, itemID uint16) {
		ack := protocol.NewPacketWriter(protocol.PROTO_NC_ITEM_USE_ACK)
		ack.WriteUint16(code)
		ack.WriteUint16(itemID)
		ack.WriteByte(invenType)
		_ = client.SendPacket(ack)
	}

	// FieldAttr.Permissions.CanItem (EldPri, KDSoccer_W)
	if !CanMapItem(player.CurrentMap) {
		sendUseErr(0x0701, 0xFFFF)
		return
	}
	// 0x00541732..0x00541769: bitmask 0x46 -> 0x0701
	if !checkItemStateMask(player, 0x46) || player.ActiveTrade != nil || player.ActiveBooth != nil {
		sendUseErr(0x0701, 0xFFFF)
		return
	}
	// 0x0054180C..0x00541899: solo invenType 8 o 9 y bounds contra vtable[+8]() (192) -> 0x0702 (sin coerción 0->9)
	if (invenType != 9 && invenType != 8) || int16(slot) >= bagPhysicalMaxSlots(invenType) {
		sendUseErr(0x0702, 0xFFFF)
		return
	}

	// 0x00541916..0x00541939: celda vacía -> 0x0703
	srcItem := h.findItemAt(player.Char.ID, invenType, int16(slot))
	if srcItem == nil {
		sendUseErr(0x0703, 0xFFFF)
		return
	}
	if h.isItemExpired(srcItem) {
		sendUseErr(0x0704, srcItem.ItemID)
		return
	}

	usedItemID := srcItem.ItemID
	if h.itemStore != nil {
		info, ok := h.itemStore.GetItemInfo(usedItemID)
		if !ok || info == nil {
			sendUseErr(0x0703, usedItemID)
			return
		}
		// 0x00541960..0x0054197F: DemandLv > Level -> 0x0708
		if info.DemandLv > 0 && uint32(player.Char.Level) < info.DemandLv {
			sendUseErr(0x0708, usedItemID)
			return
		}
		// 0x00541981..0x005419B4: lot <= 0 -> 0x0703, lot > maxLot -> 0x0702
		if srcItem.Flags <= 0 {
			sendUseErr(0x0703, usedItemID)
			return
		}
		if info.MaxLot > 0 && uint32(srcItem.Flags) > info.MaxLot {
			sendUseErr(0x0702, usedItemID)
			return
		}
		// 0x0053F623..0x0053F652: ccdb_CheckClass -> 0x0709
		if invenType == 9 {
			if allowed, known := h.itemStore.CanUseItemByClassID(usedItemID, player.Char.Job); known && !allowed {
				sendUseErr(0x0709, usedItemID)
				return
			}
		}
	}

	// 0x00541990: Cooldown de ítem / timer de uso activo -> 0x070D
	nowUse := time.Now()
	if !player.ItemUseEndAt.IsZero() && nowUse.Before(player.ItemUseEndAt) {
		sendUseErr(0x070D, usedItemID)
		return
	}
	if player.ItemCooldowns != nil {
		if cdEnd, ok := player.ItemCooldowns[usedItemID]; ok && nowUse.Before(cdEnd) {
			sendUseErr(0x070D, usedItemID)
			return
		}
	}

	// Consultar CoolTime real desde MoverMain.shn / Riding.shn / ActionEffectItem->ItemAction.shn / ActiveSkill.shn
	h.executeItemUseNow(client, player, slot, invenType)
}

// lookupItemCooldownMs resuelve el cooldown oficial en milisegundos del ítem desde sus tablas SHN reales
// (MoverMain.shn / Riding.shn con reducción de MoverUpgradeEffect.shn, ActionEffectItem->ItemAction.shn y ActiveSkill.shn).
func (h *Handler) lookupItemCooldownMs(info *item.ItemInfo, moverGrade uint8) uint32 {
	if h == nil || info == nil {
		return 0
	}
	if info.Class == 23 {
		var cool uint32
		if mv, ok := h.lookupMoverMain(info.InxName); ok && mv.CoolTime > 0 {
			cool = mv.CoolTime
		} else if rid, ok := h.lookupRiding(info.InxName); ok && rid.CoolTime > 0 {
			cool = rid.CoolTime
		}
		if cool > 0 && moverGrade > 0 {
			if eff, ok := h.lookupMoverUpgradeEffect(moverGrade); ok && eff.CastingCoolTime > 0 {
				if cool > eff.CastingCoolTime {
					cool -= eff.CastingCoolTime
				} else {
					cool = 0
				}
			}
		}
		return cool
	}
	if aeiTbl := h.getSHN("ActionEffectItem"); aeiTbl != nil {
		for i := range aeiTbl.Rows {
			if aeiTbl.Rows[i].GetUint16("SHINE_ITEM_ID") == info.ID {
				if aid := aeiTbl.Rows[i].GetUint16("ItemActionID"); aid > 0 {
					if iaTbl := h.getSHN("ItemAction"); iaTbl != nil {
						if iaRow := iaTbl.FindRowInt("ItemActionID", int64(aid)); iaRow != nil {
							if ct := iaRow.GetUint32("CoolTime"); ct > 0 {
								return ct
							}
						}
					}
				}
				break
			}
		}
	}
	if info.ItemUseSkill != "" && info.ItemUseSkill != "-" && h.dataStore != nil && h.dataStore.SkillCatalog != nil {
		if sk := h.dataStore.SkillCatalog.GetByInx(info.ItemUseSkill); sk != nil && sk.DlyTimeMs > 0 {
			return uint32(sk.DlyTimeMs)
		}
	}
	return 0
}

// executeItemUseNow ejecuta inmediatamente el efecto y consumo de un ítem (llamado directo o al completar CastingTime).
func (h *Handler) executeItemUseNow(client *network.Client, player *ZonePlayer, slot byte, invenType byte) {
	if player == nil || player.Char == nil || h.charRepo == nil {
		return
	}
	sendUseErr := func(code uint16, itemID uint16) {
		ack := protocol.NewPacketWriter(protocol.PROTO_NC_ITEM_USE_ACK)
		ack.WriteUint16(code)
		ack.WriteUint16(itemID)
		ack.WriteByte(invenType)
		_ = client.SendPacket(ack)
	}
	srcItem := h.findItemAt(player.Char.ID, invenType, int16(slot))
	if srcItem == nil {
		sendUseErr(0x0703, 0xFFFF)
		return
	}
	usedItemID := srcItem.ItemID
	usedItemName := ""
	var usedItemInfo *item.ItemInfo
	if h.itemStore != nil {
		if info, ok := h.itemStore.GetItemInfo(usedItemID); ok && info != nil {
			usedItemInfo = info
			usedItemName = info.InxName
		}
	}
	nowUse := time.Now()

	// sp_ItemUseReq_Equip (0x005415D0..0x0054167F): Box 8 dispara ItemActionObserveManager / efecto sin consumir el ítem equipado
	if invenType == 8 {
		if player.ItemActions != nil {
			h.EventRunByItemUse(player, usedItemID)
		}
		if usedItemInfo != nil {
			_ = h.applySpecialItemUseEffect(player, srcItem, usedItemInfo)
		}
		sendUseErr(0x0700, usedItemID)
		// PROTO_NC_ITEM_USECOMPLETE_CMD (0x301A, 0B payload, Zone.exe 0x0053FE8C)
		compCmd := protocol.NewPacketWriter(protocol.PROTO_NC_ITEM_USECOMPLETE_CMD)
		_ = client.SendPacket(compCmd)
		return
	}

	// UseItemRide (Class 23: Riding / Mover): invoca/monta o desmonta SIN consumir el ítem del inventario
	if usedItemInfo != nil && usedItemInfo.Class == 23 {
		if h.handleUseMoverItem(client, player, srcItem, usedItemInfo) {
			return
		}
	}

	// Si el ítem usado es un cofre de tesoro / MysteryVault / KQBox, abrir recompensa oficial
	if _, opened := h.openTreasureChestItem(player, srcItem); opened {
		sendUseErr(0x0700, usedItemID)
		compCmd := protocol.NewPacketWriter(protocol.PROTO_NC_ITEM_USECOMPLETE_CMD)
		_ = client.SendPacket(compCmd)
		return
	}

	// Aplicar efectos desde ItemUseEffect.shn (so_ply_ItemEffect VA 0x0059C730, tabla 0x0059CAB8)
	hpChanged := false
	spChanged := false
	if h.itemStore != nil {
		if eff, hasEff := h.itemStore.GetItemUseEffect(usedItemName); hasEff && eff != nil {
			applyEff := func(effectType uint32, v uint16) {
				val := int(v)
				switch effectType {
				case 0: // Recover HP
					if val == 0 {
						return
					}
					player.Char.CurHP += val
					if player.Char.CurHP > player.MaxHP {
						player.Char.CurHP = player.MaxHP
					}
					hpChanged = true
				case 1: // Recover SP
					if val == 0 {
						return
					}
					player.Char.CurSP += val
					if player.Char.CurSP > player.MaxSP {
						player.Char.CurSP = player.MaxSP
					}
					spChanged = true
				case 2: // 0x0059C950: smo_CureCurse(0x21 = Poison, val)
					h.removePlayerAbStatesBySubState(player, 0x21)
				case 3: // 0x0059C95C: smo_CureCurse(0x22 = Disease, val)
					h.removePlayerAbStatesBySubState(player, 0x22)
				case 4: // 0x0059C968: AbState apply (as_FromIndex): en ItemUseEffect.shn las 117 filas usan UseAbstateName + UseValue(strength)
					strength := val
					if strength <= 0 {
						strength = 1
					}
					var abID uint16
					var abName string
					var abDur time.Duration
					var sub *SubAbStateDef
					if eff.UseAbstateName != "" && eff.UseAbstateName != "-" {
						if id, dur, def, sDef, ok := h.resolveAbStateInfo(eff.UseAbstateName, strength); ok && id > 0 {
							abID = id
							abDur = dur
							sub = sDef
							if def != nil {
								abName = def.InxName
							} else {
								abName = eff.UseAbstateName
							}
						} else if id, dur := h.resolveAbStateByInx(eff.UseAbstateName); id > 0 {
							abID = id
							abName = eff.UseAbstateName
							abDur = dur
						}
					}
					if abID == 0 && eff.UseAbstateIndex > 0 {
						abID = uint16(eff.UseAbstateIndex)
						abName, abDur = h.resolveAbStateDuration(abID)
					}
					if abID > 0 {
						h.applyOneAbStateToPlayer(player, abID, abName, strength, abDur, true, sub)
					}
				case 5: // UE_CURSEREMOVE (0x23 = Curse)
					h.removePlayerAbStatesBySubState(player, 0x23)
				case 7: // 0x0059C860..0x0059C88E: Full HP & SP (push 0x1869F = 99999)
					player.Char.CurHP = player.MaxHP
					player.Char.CurSP = player.MaxSP
					hpChanged = true
					spChanged = true
				case 8: // 0x0059C8F4..0x0059C94B: curar 9 debuff SubStates
					for _, ss := range []uint16{0x21, 0x22, 0x23, 0x15, 0x16, 0x17, 0x1B, 0x1C, 0x60} {
						h.removePlayerAbStatesBySubState(player, ss)
					}
				case 9: // UE_ACTIONITEM: disparar ItemAction por ID de ítem
					h.triggerItemActionsForItemID(player, usedItemID)
				}
			}
			applyEff(eff.UseEffectA, eff.UseValueA)
			applyEff(eff.UseEffectB, eff.UseValueB)
			applyEff(eff.UseEffectC, eff.UseValueC)
		}
	}

	// Subclases UseEffect::UseItem* (StatClear, SkillErase, AmountHP/MP, StateItem, ChargedBuff, SkillScroll, HorseFood, Capsule, GBCoin, MobCard, WTL, MiniHouse, ActionItem, Pet)
	specRes := h.applySpecialItemUseEffect(player, srcItem, usedItemInfo)
	if specRes.errCode != 0 {
		sendUseErr(specRes.errCode, usedItemID)
		compCmd := protocol.NewPacketWriter(protocol.PROTO_NC_ITEM_USECOMPLETE_CMD)
		_ = client.SendPacket(compCmd)
		// Fiesta.bin.c:27639 (0x301B -> dat_a8d120 = 0): desbloquea el inventario si quedó pendiente.
		unlockCmd := protocol.NewPacketWriter(protocol.PROTO_NC_ITEM_PICKOTHER_ACK)
		_ = client.SendPacket(unlockCmd)
		return
	}
	if specRes.hpChanged {
		hpChanged = true
	}
	if specRes.spChanged {
		spChanged = true
	}

	if hpChanged {
		hpPkt := protocol.NewPacketWriter(protocol.PROTO_NC_BAT_HPCHANGE_CMD)
		hpPkt.WriteUint32(uint32(player.Char.CurHP))
		hpPkt.WriteUint16(player.NextHPChangeOrder())
		_ = client.SendPacket(hpPkt)
	}
	if spChanged {
		spPkt := protocol.NewPacketWriter(protocol.PROTO_NC_BAT_SPCHANGE_CMD)
		spPkt.WriteUint32(uint32(player.Char.CurSP))
		_ = client.SendPacket(spPkt)
	}
	if hpChanged || spChanged {
		_ = h.charRepo.SaveCharStats(player.Char.ID, int16(player.Char.CurHP), int16(player.Char.CurSP), player.StonesHP, player.StonesSP)
	}

	// Registrar y persistir cooldown desde tablas SHN reales (MoverMain/Riding/ItemAction/ActiveSkill)
	if ct := h.lookupItemCooldownMs(usedItemInfo, 0); ct > 0 {
		if player.ItemCooldowns == nil {
			player.ItemCooldowns = make(map[uint16]time.Time)
		}
		cdEnd := nowUse.Add(time.Duration(ct) * time.Millisecond)
		player.ItemCooldowns[usedItemID] = cdEnd
		if h.charRepo != nil {
			_ = h.charRepo.SetItemActionCoolTime(player.Char.ID, int16(usedItemID), cdEnd)
		}
	}

	// Consumir 1 unidad del ítem en Box 9 (salvo subclases no consumibles / AmountHP con saldo restante)
	if !specRes.skipConsume {
		curLot := srcItem.Flags
		if curLot <= 1 {
			_ = h.charRepo.DeleteItem(srcItem.ItemKey)
			h.sendCellChange(client, invenType, int16(slot), nil, 0xFFFF)
		} else {
			srcItem.Flags = curLot - 1
			_ = h.charRepo.UpdateItemFlags(srcItem.ItemKey, int(srcItem.Flags))
			h.sendCellChange(client, invenType, int16(slot), srcItem, 0xFFFF)
		}
	} else if h.activateTimedItemIfNeeded(srcItem) {
		h.sendCellChangeFull(client, invenType, int16(slot), srcItem, 0xFFFF)
	}

	// Broadcast PROTO_NC_ITEM_SOMEONEUSE_CMD (0x3029, 12B)
	if player.CurrentMap != nil {
		someUse := protocol.NewPacketWriter(protocol.PROTO_NC_ITEM_SOMEONEUSE_CMD)
		someUse.WriteUint16(player.MapObjectID)
		someUse.WriteInt32(int32(player.Char.XPos))
		someUse.WriteInt32(int32(player.Char.YPos))
		someUse.WriteUint16(usedItemID)
		player.CurrentMap.Broadcast(someUse, 0)
	}

	// Enviar PROTO_NC_ITEM_USE_ACK (0x3016, 5B) y PROTO_NC_ITEM_USECOMPLETE_CMD (0x301A, 0B, Zone.exe 0x0053FE8C)
	sendUseErr(0x0700, usedItemID)
	compCmd := protocol.NewPacketWriter(protocol.PROTO_NC_ITEM_USECOMPLETE_CMD)
	_ = client.SendPacket(compCmd)

	// Hook oficial FieldMap::LuaField+0x20 PlyItemUse
	if player.CurrentMap != nil {
		player.CurrentMap.NotifyPlayerItemUse(player, usedItemID)
	}

	// UseItemRecallScroll::uib_Effect (Zone.exe VA 0x00599BF0) o UseSilverWings/MemoryFeather
	if CanMapLinkOut(player.CurrentMap) {
		if specRes.warpMap != "" {
			if _, dstF := h.canEnterField(player, specRes.warpMap); CanMapLinkIn(dstF) {
				h.WarpPlayer(player, specRes.warpMap, specRes.warpX, specRes.warpY, 0)
			}
		} else if usedItemName != "" && h.dataStore != nil && h.dataStore.MiscStore != nil {
			if rc, ok := h.dataStore.MiscStore.GetRecallCoord(usedItemName); ok && rc != nil && rc.MapName != "" {
				if _, dstF := h.canEnterField(player, rc.MapName); CanMapLinkIn(dstF) {
					h.WarpPlayer(player, rc.MapName, rc.X, rc.Y, 0)
				}
			}
		}
	}
}

func (h *Handler) removePlayerAbStatesBySubState(player *ZonePlayer, subState uint16) {
	if player == nil || len(player.ActiveStates) == 0 {
		return
	}
	var toRemove []uint16
	var skillCat *SkillCatalog
	if h != nil && h.dataStore != nil {
		skillCat = h.dataStore.SkillCatalog
	}
	for id, st := range player.ActiveStates {
		if id == subState {
			toRemove = append(toRemove, id)
			continue
		}
		if skillCat == nil || st == nil {
			continue
		}
		def := skillCat.LookupAbStateByAnyID(id)
		if def == nil && st.Name != "" {
			def = skillCat.LookupAbState(st.Name)
		}
		if def == nil {
			continue
		}
		if def.ID == subState || def.RawID == subState {
			toRemove = append(toRemove, id)
			continue
		}
		if sub := skillCat.LookupSubAbState(def.SubAbState, st.Level); sub != nil && uint16(sub.Type) == subState {
			toRemove = append(toRemove, id)
		}
	}
	for _, id := range toRemove {
		if h != nil {
			h.removeAndNotifyPlayerAbState(player, player.CurrentMap, id)
		} else {
			player.RemoveAbState(id)
		}
	}
}

// handleAutoArrangeInven implementa sp_NC_ITEM_AUTO_ARRANGE_INVEN_REQ (0x304A, VA 0x0051C360)
// y so_ply_ArrangeInven (VA 0x00563500):
//   - Bitmask 0x46 -> 0x30AA; Booth (state 6) -> 0x30AB; Trade -> 0x30AC; Cooldown 50 ticks (5s) -> 0x30A9
//   - Fusiona stacks parciales con mismo ItemID (MaxLot > 1), ordena con nClassifyGrade + DemandLv desc
//   - Envía PROTO_NC_ITEM_AUTO_ARRANGE_INVEN_ACK (0x304B, 0x30A8) PRIMERO, luego cambios de celda.
func (h *Handler) handleAutoArrangeInven(client *network.Client, pkt *protocol.Packet) {
	player, ok := h.getPlayer(client)
	if !ok || player == nil || player.Char == nil || h.charRepo == nil {
		return
	}

	sendArrangeAck := func(code uint16) {
		ack := protocol.NewPacketWriter(protocol.PROTO_NC_ITEM_AUTO_ARRANGE_INVEN_ACK)
		ack.WriteUint16(code)
		_ = client.SendPacket(ack)
	}

	// 0x0051C3E8..0x0051C41B: bitmask 0x46 -> 0x30AA
	if !checkItemStateMask(player, 0x46) {
		sendArrangeAck(0x30AA)
		return
	}
	// 0x0051C46D..0x0051C477: Booth (state 6) -> 0x30AB
	if player.ActiveBooth != nil || player.State == 6 {
		sendArrangeAck(0x30AB)
		return
	}
	// 0x0051C4AA..0x0051C4B8: Trade -> 0x30AC
	if player.ActiveTrade != nil {
		sendArrangeAck(0x30AC)
		return
	}
	// 0x0051C4BD..0x0051C4D2: so_ply_ArrangeInvenDelayCheck (50 ticks = 5s) -> 0x30A9
	if !player.LastArrangeAt.IsZero() && time.Since(player.LastArrangeAt) < 5*time.Second {
		sendArrangeAck(0x30A9)
		return
	}
	player.LastArrangeAt = time.Now()

	items, err := h.charRepo.GetCharacterItems(player.Char.ID)
	if err != nil {
		log.Printf("[Zone][%s] auto-arrange: failed to load inventory for character %d: %v",
			client.RemoteAddr(), player.Char.ID, err)
		return
	}
	rawInven := make([]*database.Item, 0, len(items))
	oldSlots := make([]int16, 0, len(items))
	for _, it := range items {
		if it != nil && it.StorageType == 9 {
			rawInven = append(rawInven, it)
			oldSlots = append(oldSlots, it.Storage)
		}
	}

	// Ordenar y fusionar stacks parciales (0x00563750..0x005637D3)
	sortInventoryItems(rawInven, h.itemStore)
	inventory := make([]*database.Item, 0, len(rawInven))
	for _, it := range rawInven {
		merged := false
		if h.itemStore != nil && len(inventory) > 0 {
			if info, ok := h.itemStore.GetItemInfo(it.ItemID); ok && info != nil && info.MaxLot > 1 {
				prev := inventory[len(inventory)-1]
				if prev.ItemID == it.ItemID {
					prevLot := uint32(prev.Flags)
					if prevLot == 0 {
						prevLot = 1
					}
					curLot := uint32(it.Flags)
					if curLot == 0 {
						curLot = 1
					}
					if prevLot < info.MaxLot {
						space := info.MaxLot - prevLot
						if curLot <= space {
							prev.Flags = int32(prevLot + curLot)
							_ = h.charRepo.UpdateItemFlags(prev.ItemKey, int(prev.Flags))
							_ = h.charRepo.DeleteItem(it.ItemKey)
							merged = true
						} else {
							prev.Flags = int32(info.MaxLot)
							it.Flags = int32(curLot - space)
							_ = h.charRepo.UpdateItemFlags(prev.ItemKey, int(prev.Flags))
							_ = h.charRepo.UpdateItemFlags(it.ItemKey, int(it.Flags))
						}
					}
				}
			}
		}
		if !merged {
			inventory = append(inventory, it)
		}
	}

	itemKeys := make([]int64, len(inventory))
	for i, it := range inventory {
		itemKeys[i] = it.ItemKey
	}
	if err := h.charRepo.ArrangeInventory(player.Char.ID, itemKeys); err != nil {
		log.Printf("[Zone][%s] auto-arrange: failed to persist inventory for character %d: %v",
			client.RemoteAddr(), player.Char.ID, err)
		return
	}

	// 0x0051C521..0x0051C53A: emite PROTO_NC_ITEM_AUTO_ARRANGE_INVEN_ACK (0x30A8) PRIMERO
	sendArrangeAck(0x30A8)

	for _, slot := range oldSlots {
		h.sendCellChange(client, 9, slot, nil, 0xFFFF)
	}
	for slot, it := range inventory {
		it.Storage = int16(slot)
		it.StorageType = 9
		h.sendCellChange(client, 9, int16(slot), it, 0xFFFF)
	}
}

// handleSoulStoneHPBuy implementa sp_NC_SOULSTONE_HP_BUY_REQ (0x5001) y gds_NC_ITEMDB_BUYHPSOULSTONESUC_ACK (VA 0x52D820):
//   - Lee number (uint16)
//   - Descuenta el precio en Cen (10 Cen por piedra en Nivel 1 o según Level), incrementa StonesHP
//   - Envía PROTO_NC_SOULSTONE_HP_BUY_ACK (0x5003), PROTO_NC_ITEM_BUY_ACK (0x3004 = 0x0201) y PROTO_NC_CHAR_CENCHANGE_CMD (0x1033)
func (h *Handler) handleSoulStoneHPBuy(client *network.Client, pkt *protocol.Packet) {
	player, ok := h.getPlayer(client)
	if !ok || player == nil || player.Char == nil || h.charRepo == nil {
		return
	}

	buyNum, err := pkt.Reader.ReadUint16()
	if err != nil || buyNum == 0 {
		return
	}
	if !checkItemStateMask(player, 0x46) || player.ActiveTrade != nil || player.ActiveBooth != nil {
		fail := protocol.NewPacketWriter(protocol.PROTO_NC_SOULSTONE_BUYFAIL_ACK)
		fail.WriteUint16(0x0743)
		_ = client.SendPacket(fail)
		return
	}
	player.moneyMu.Lock()
	defer player.moneyMu.Unlock()

	maxStone := int(player.MaxStonesHP)
	if player.LevelParam.MAXSoulHP > 0 {
		maxStone = player.LevelParam.MAXSoulHP
	}
	if int(player.StonesHP)+int(buyNum) > maxStone {
		fail := protocol.NewPacketWriter(protocol.PROTO_NC_SOULSTONE_BUYFAIL_ACK)
		fail.WriteUint16(0x0742) // Max stones exceeded
		_ = client.SendPacket(fail)
		return
	}

	// Precio oficial por piedra desde ClassParam (LevelParam.PriceHPStone)
	totalCost := int64(player.LevelParam.PriceHPStone) * int64(buyNum)
	if player.Char.TCharacterState.Money < totalCost {
		fail := protocol.NewPacketWriter(protocol.PROTO_NC_SOULSTONE_BUYFAIL_ACK)
		fail.WriteUint16(0x0743) // Insufficient money
		_ = client.SendPacket(fail)
		return
	}
	if okSub, err := h.charRepo.SubCharMoney(player.Char.ID, totalCost); err != nil || !okSub {
		fail := protocol.NewPacketWriter(protocol.PROTO_NC_SOULSTONE_BUYFAIL_ACK)
		fail.WriteUint16(0x0743)
		_ = client.SendPacket(fail)
		return
	}

	player.Char.TCharacterState.Money -= totalCost
	player.StonesHP += int16(buyNum)
	player.Char.TCharacterState.HPStones = player.StonesHP

	_ = h.charRepo.SaveCharStats(player.Char.ID, int16(player.Char.CurHP), int16(player.Char.CurSP), player.StonesHP, player.StonesSP)

	// 1. PROTO_NC_SOULSTONE_HP_BUY_ACK (0x5003, 2B: totalnumber)
	buyAck := protocol.NewPacketWriter(protocol.PROTO_NC_SOULSTONE_HP_BUY_ACK)
	buyAck.WriteUint16(uint16(player.StonesHP))
	_ = client.SendPacket(buyAck)

	// 2. PROTO_NC_ITEM_BUY_ACK (0x3004, 2B: err = 0x0201)
	itemBuyAck := protocol.NewPacketWriter(protocol.PROTO_NC_ITEM_BUY_ACK)
	itemBuyAck.WriteUint16(0x0201)
	_ = client.SendPacket(itemBuyAck)

	// 3. PROTO_NC_CHAR_CENCHANGE_CMD (0x1033, 8B: cen uint64)
	cenCmd := protocol.NewPacketWriter(protocol.PROTO_NC_CHAR_CENCHANGE_CMD)
	cenCmd.WriteUint64(uint64(player.Char.TCharacterState.Money))
	_ = client.SendPacket(cenCmd)
}

// handleSoulStoneSPBuy implementa sp_NC_SOULSTONE_SP_BUY_REQ (0x5002) y gds_NC_ITEMDB_BUYSPSOULSTONESUC_ACK (VA 0x52ED00):
func (h *Handler) handleSoulStoneSPBuy(client *network.Client, pkt *protocol.Packet) {
	player, ok := h.getPlayer(client)
	if !ok || player == nil || player.Char == nil || h.charRepo == nil {
		return
	}

	buyNum, err := pkt.Reader.ReadUint16()
	if err != nil || buyNum == 0 {
		return
	}
	if !checkItemStateMask(player, 0x46) || player.ActiveTrade != nil || player.ActiveBooth != nil {
		fail := protocol.NewPacketWriter(protocol.PROTO_NC_SOULSTONE_BUYFAIL_ACK)
		fail.WriteUint16(0x0743)
		_ = client.SendPacket(fail)
		return
	}
	player.moneyMu.Lock()
	defer player.moneyMu.Unlock()

	maxStone := int(player.MaxStonesSP)
	if player.LevelParam.MAXSoulSP > 0 {
		maxStone = player.LevelParam.MAXSoulSP
	}
	if int(player.StonesSP)+int(buyNum) > maxStone {
		fail := protocol.NewPacketWriter(protocol.PROTO_NC_SOULSTONE_BUYFAIL_ACK)
		fail.WriteUint16(0x0742) // Max stones exceeded
		_ = client.SendPacket(fail)
		return
	}

	// Precio oficial por piedra desde ClassParam (LevelParam.PriceSPStone)
	totalCost := int64(player.LevelParam.PriceSPStone) * int64(buyNum)
	if player.Char.TCharacterState.Money < totalCost {
		fail := protocol.NewPacketWriter(protocol.PROTO_NC_SOULSTONE_BUYFAIL_ACK)
		fail.WriteUint16(0x0743) // Insufficient money
		_ = client.SendPacket(fail)
		return
	}
	if okSub, err := h.charRepo.SubCharMoney(player.Char.ID, totalCost); err != nil || !okSub {
		fail := protocol.NewPacketWriter(protocol.PROTO_NC_SOULSTONE_BUYFAIL_ACK)
		fail.WriteUint16(0x0743)
		_ = client.SendPacket(fail)
		return
	}

	player.Char.TCharacterState.Money -= totalCost
	player.StonesSP += int16(buyNum)
	player.Char.TCharacterState.SPStones = player.StonesSP

	_ = h.charRepo.SaveCharStats(player.Char.ID, int16(player.Char.CurHP), int16(player.Char.CurSP), player.StonesHP, player.StonesSP)

	// 1. PROTO_NC_SOULSTONE_SP_BUY_ACK (0x5004, 2B: totalnumber)
	buyAck := protocol.NewPacketWriter(protocol.PROTO_NC_SOULSTONE_SP_BUY_ACK)
	buyAck.WriteUint16(uint16(player.StonesSP))
	_ = client.SendPacket(buyAck)

	// 2. PROTO_NC_ITEM_BUY_ACK (0x3004, 2B: err = 0x0201)
	itemBuyAck := protocol.NewPacketWriter(protocol.PROTO_NC_ITEM_BUY_ACK)
	itemBuyAck.WriteUint16(0x0201)
	_ = client.SendPacket(itemBuyAck)

	// 3. PROTO_NC_CHAR_CENCHANGE_CMD (0x1033, 8B: cen uint64)
	cenCmd := protocol.NewPacketWriter(protocol.PROTO_NC_CHAR_CENCHANGE_CMD)
	cenCmd.WriteUint64(uint64(player.Char.TCharacterState.Money))
	_ = client.SendPacket(cenCmd)
}

// handleSoulStoneHPUse implementa sp_NC_SOULSTONE_HP_USE_REQ (0x5007, VA 0x589510) + sp_HPStoneUse (VA 0x589180):
//   - Verifica estado válido (mask 0x56), HP < MaxHP, cooldown 7.0s (0x46 ticks), StonesHP > 0 y CanMapStone
//   - Decrementa StonesHP en 1, recupera LevelParam.SoulHP de HP (topado a EffectiveMaxHP)
//   - Transmite PROTO_NC_SOULSTONE_HP_SOMEONEUSE_CMD (0x500B, 2B) al mapa
//   - Envía PROTO_NC_SOULSTONE_HP_USESUC_ACK (0x5008, 0B) y PROTO_NC_BAT_HPCHANGE_CMD (0x240E, 6B)
func (h *Handler) handleSoulStoneHPUse(client *network.Client, pkt *protocol.Packet) {
	player, ok := h.getPlayer(client)
	if !ok || player == nil || player.Char == nil || h.charRepo == nil {
		return
	}

	effMaxHP := int(player.EffectiveMaxHP())
	now := time.Now()
	if !checkItemStateMask(player, 0x56) || player.Char.CurHP <= 0 || player.Char.CurHP >= effMaxHP ||
		player.StonesHP <= 0 || !CanMapStone(player.CurrentMap) ||
		(!player.LastHPStoneUseAt.IsZero() && now.Sub(player.LastHPStoneUseAt) < 7*time.Second) {
		fail := protocol.NewPacketWriter(protocol.PROTO_NC_SOULSTONE_USEFAIL_ACK)
		_ = client.SendPacket(fail)
		return
	}

	player.LastHPStoneUseAt = now
	player.StonesHP--
	player.Char.TCharacterState.HPStones = player.StonesHP

	recoverHP := player.LevelParam.SoulHP
	player.Char.CurHP += recoverHP
	if player.Char.CurHP > effMaxHP {
		player.Char.CurHP = effMaxHP
	}

	_ = h.charRepo.SaveCharStats(player.Char.ID, int16(player.Char.CurHP), int16(player.Char.CurSP), player.StonesHP, player.StonesSP)

	if player.CurrentMap != nil {
		someCmd := protocol.NewPacketWriter(protocol.PROTO_NC_SOULSTONE_HP_SOMEONEUSE_CMD)
		someCmd.WriteUint16(player.MapObjectID)
		player.CurrentMap.Broadcast(someCmd, 0)
	}

	sucAck := protocol.NewPacketWriter(protocol.PROTO_NC_SOULSTONE_HP_USESUC_ACK)
	_ = client.SendPacket(sucAck)

	hpCmd := protocol.NewPacketWriter(protocol.PROTO_NC_BAT_HPCHANGE_CMD)
	hpCmd.WriteUint32(uint32(player.Char.CurHP))
	hpCmd.WriteUint16(player.NextHPChangeOrder()) // hpchangeorder
	_ = client.SendPacket(hpCmd)
}

// handleSoulStoneSPUse implementa sp_NC_SOULSTONE_SP_USE_REQ (0x5009) + sp_SPStoneUse (VA 0x588A40):
//   - Verifica estado válido (mask 0x56), SP < MaxSP, cooldown 7.0s (0x46 ticks), StonesSP > 0 y CanMapStone
//   - Decrementa StonesSP en 1, recupera LevelParam.SoulSP de SP (topado a EffectiveMaxSP)
//   - Transmite PROTO_NC_SOULSTONE_SP_SOMEONEUSE_CMD (0x500C, 2B) al mapa
//   - Envía PROTO_NC_SOULSTONE_SP_USESUC_ACK (0x500A, 0B) y PROTO_NC_BAT_SPCHANGE_CMD (0x240F, 4B)
func (h *Handler) handleSoulStoneSPUse(client *network.Client, pkt *protocol.Packet) {
	player, ok := h.getPlayer(client)
	if !ok || player == nil || player.Char == nil || h.charRepo == nil {
		return
	}

	effMaxSP := int(player.EffectiveMaxSP())
	now := time.Now()
	if !checkItemStateMask(player, 0x56) || player.Char.CurHP <= 0 || player.Char.CurSP >= effMaxSP ||
		player.StonesSP <= 0 || !CanMapStone(player.CurrentMap) ||
		(!player.LastSPStoneUseAt.IsZero() && now.Sub(player.LastSPStoneUseAt) < 7*time.Second) {
		fail := protocol.NewPacketWriter(protocol.PROTO_NC_SOULSTONE_USEFAIL_ACK)
		_ = client.SendPacket(fail)
		return
	}

	player.LastSPStoneUseAt = now
	player.StonesSP--
	player.Char.TCharacterState.SPStones = player.StonesSP

	recoverSP := player.LevelParam.SoulSP
	player.Char.CurSP += recoverSP
	if player.Char.CurSP > effMaxSP {
		player.Char.CurSP = effMaxSP
	}

	_ = h.charRepo.SaveCharStats(player.Char.ID, int16(player.Char.CurHP), int16(player.Char.CurSP), player.StonesHP, player.StonesSP)

	if player.CurrentMap != nil {
		someCmd := protocol.NewPacketWriter(protocol.PROTO_NC_SOULSTONE_SP_SOMEONEUSE_CMD)
		someCmd.WriteUint16(player.MapObjectID)
		player.CurrentMap.Broadcast(someCmd, 0)
	}

	sucAck := protocol.NewPacketWriter(protocol.PROTO_NC_SOULSTONE_SP_USESUC_ACK)
	_ = client.SendPacket(sucAck)

	spCmd := protocol.NewPacketWriter(protocol.PROTO_NC_BAT_SPCHANGE_CMD)
	spCmd.WriteUint32(uint32(player.Char.CurSP))
	_ = client.SendPacket(spCmd)
}

const slotWeapon byte = 12 // ItemEquipEnum::ITEMEQUIP_RIGHTHAND (Slot_Weapon)
