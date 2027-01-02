package protocol

// ============================================================================
// Estructuras Oficiales C++ (#pragma pack(push, 1)) de WorldManager y Character
// ============================================================================

// PROTO_NC_CHAR_MASPUP_CMD (size = 1 bytes)
type PROTO_NC_CHAR_MASPUP_CMD_DATA struct {}

// PROTO_NC_HOLY_PROMISE_ADD_CMD (size = 28 bytes)
type PROTO_NC_HOLY_PROMISE_ADD_CMD_DATA struct {
	Error                            uint16               // offset: 0, size: 2 bytes
	MemberInfo                       [26]byte             // offset: 2, size: 26 bytes
}

// PROTO_NC_HOLY_PROMISE_CENTRANSFER_RNG (size = 35 bytes)
type PROTO_NC_HOLY_PROMISE_CENTRANSFER_RNG_DATA struct {
	Start                            [7]byte              // offset: 0, size: 7 bytes
	Upper                            uint32               // offset: 7, size: 4 bytes
	Cen                              uint32               // offset: 11, size: 4 bytes
	Lower                            Name5                // offset: 15, size: 20 bytes
}

// PROTO_NC_HOLY_PROMISE_CLIENT_GET_REMAIN_MONEY_CMD (size = 8 bytes)
type PROTO_NC_HOLY_PROMISE_CLIENT_GET_REMAIN_MONEY_CMD_DATA struct {
	NMoney                           uint64               // offset: 0, size: 8 bytes
}

// PROTO_NC_HOLY_PROMISE_DB_DEL_CHAR_ACK (size = 6 bytes)
type PROTO_NC_HOLY_PROMISE_DB_DEL_CHAR_ACK_DATA struct {
	NCharNo                          uint32               // offset: 0, size: 4 bytes
	DBError                          uint16               // offset: 4, size: 2 bytes
}

// PROTO_NC_HOLY_PROMISE_DB_DEL_CHAR_REQ (size = 4 bytes)
type PROTO_NC_HOLY_PROMISE_DB_DEL_CHAR_REQ_DATA struct {
	NCharNo                          uint32               // offset: 0, size: 4 bytes
}

// PROTO_NC_HOLY_PROMISE_DB_DEL_DOWN_ACK (size = 30 bytes)
type PROTO_NC_HOLY_PROMISE_DB_DEL_DOWN_ACK_DATA struct {
	NCharNo                          uint32               // offset: 0, size: 4 bytes
	NDownCharNo                      uint32               // offset: 4, size: 4 bytes
	DownCharID                       Name5                // offset: 8, size: 20 bytes
	DBError                          uint16               // offset: 28, size: 2 bytes
}

// PROTO_NC_HOLY_PROMISE_DB_DEL_DOWN_REQ (size = 28 bytes)
type PROTO_NC_HOLY_PROMISE_DB_DEL_DOWN_REQ_DATA struct {
	NCharNo                          uint32               // offset: 0, size: 4 bytes
	NDownCharNo                      uint32               // offset: 4, size: 4 bytes
	DownCharID                       Name5                // offset: 8, size: 20 bytes
}

// PROTO_NC_HOLY_PROMISE_DB_DEL_UP_ACK (size = 11 bytes)
type PROTO_NC_HOLY_PROMISE_DB_DEL_UP_ACK_DATA struct {
	NCharNo                          uint32               // offset: 0, size: 4 bytes
	NUpCharNo                        uint32               // offset: 4, size: 4 bytes
	NDelCmdType                      uint8                // offset: 8, size: 1 bytes
	DBError                          uint16               // offset: 9, size: 2 bytes
}

// PROTO_NC_HOLY_PROMISE_DB_DEL_UP_REQ (size = 9 bytes)
type PROTO_NC_HOLY_PROMISE_DB_DEL_UP_REQ_DATA struct {
	NCharNo                          uint32               // offset: 0, size: 4 bytes
	NUpCharNo                        uint32               // offset: 4, size: 4 bytes
	NDelCmdType                      uint8                // offset: 8, size: 1 bytes
}

// PROTO_NC_HOLY_PROMISE_DB_GET_CEN_REWARD_ACK (size = 16 bytes)
type PROTO_NC_HOLY_PROMISE_DB_GET_CEN_REWARD_ACK_DATA struct {
	Header                           NETPACKETZONEHEADER  // offset: 0, size: 6 bytes
	NError                           uint16               // offset: 6, size: 2 bytes
	NMoney                           uint64               // offset: 8, size: 8 bytes
}

// PROTO_NC_HOLY_PROMISE_DB_GET_CEN_REWARD_REQ (size = 6 bytes)
type PROTO_NC_HOLY_PROMISE_DB_GET_CEN_REWARD_REQ_DATA struct {
	Header                           NETPACKETZONEHEADER  // offset: 0, size: 6 bytes
}

// PROTO_NC_HOLY_PROMISE_DB_GET_MEMBER_ACK (size = 8 bytes)
type PROTO_NC_HOLY_PROMISE_DB_GET_MEMBER_ACK_DATA struct {
	NCharNo                          uint32               // offset: 0, size: 4 bytes
	DBError                          uint16               // offset: 4, size: 2 bytes
	NPart                            uint8                // offset: 6, size: 1 bytes
	NMemberCount                     uint8                // offset: 7, size: 1 bytes
	MemberInfo                       [0]byte              // offset: 8, flexible array member
}

// PROTO_NC_HOLY_PROMISE_DB_GET_REMAIN_MONEY_CMD (size = 12 bytes)
type PROTO_NC_HOLY_PROMISE_DB_GET_REMAIN_MONEY_CMD_DATA struct {
	NCharNo                          uint32               // offset: 0, size: 4 bytes
	NMoney                           uint64               // offset: 4, size: 8 bytes
}

// PROTO_NC_HOLY_PROMISE_DB_GET_UP_ACK (size = 48 bytes)
type PROTO_NC_HOLY_PROMISE_DB_GET_UP_ACK_DATA struct {
	NCharNo                          uint32               // offset: 0, size: 4 bytes
	DBError                          uint16               // offset: 4, size: 2 bytes
	UpMemberInfo                     [42]byte             // offset: 6, size: 42 bytes
}

// PROTO_NC_HOLY_PROMISE_DB_REWARD_ACK (size = 9 bytes)
type PROTO_NC_HOLY_PROMISE_DB_REWARD_ACK_DATA struct {
	NCharNo                          uint32               // offset: 0, size: 4 bytes
	NClass                           uint8                // offset: 4, size: 1 bytes
	NLevel                           uint8                // offset: 5, size: 1 bytes
	DBError                          uint16               // offset: 6, size: 2 bytes
	NNumOfItems                      uint8                // offset: 8, size: 1 bytes
	RewardList                       [0]byte              // offset: 9, flexible array member
}

// PROTO_NC_HOLY_PROMISE_DB_REWARD_REQ (size = 6 bytes)
type PROTO_NC_HOLY_PROMISE_DB_REWARD_REQ_DATA struct {
	NCharNo                          uint32               // offset: 0, size: 4 bytes
	NClass                           uint8                // offset: 4, size: 1 bytes
	NLevel                           uint8                // offset: 5, size: 1 bytes
}

// PROTO_NC_HOLY_PROMISE_DB_SET_DATE_ACK (size = 14 bytes)
type PROTO_NC_HOLY_PROMISE_DB_SET_DATE_ACK_DATA struct {
	NCharNo                          uint32               // offset: 0, size: 4 bytes
	RejoinableDate                   uint32               // offset: 4, size: 4 bytes
	MemberAcceptableDate             uint32               // offset: 8, size: 4 bytes
	DBError                          uint16               // offset: 12, size: 2 bytes
}

// PROTO_NC_HOLY_PROMISE_DB_SET_DATE_REQ (size = 12 bytes)
type PROTO_NC_HOLY_PROMISE_DB_SET_DATE_REQ_DATA struct {
	NCharNo                          uint32               // offset: 0, size: 4 bytes
	RejoinableDate                   uint32               // offset: 4, size: 4 bytes
	MemberAcceptableDate             uint32               // offset: 8, size: 4 bytes
}

// PROTO_NC_HOLY_PROMISE_DB_SET_UP_ACK (size = 86 bytes)
type PROTO_NC_HOLY_PROMISE_DB_SET_UP_ACK_DATA struct {
	ReqInfo                          [42]byte             // offset: 0, size: 42 bytes
	UpInfo                           [42]byte             // offset: 42, size: 42 bytes
	DBError                          uint16               // offset: 84, size: 2 bytes
}

// PROTO_NC_HOLY_PROMISE_DB_SET_UP_REQ (size = 84 bytes)
type PROTO_NC_HOLY_PROMISE_DB_SET_UP_REQ_DATA struct {
	ReqInfo                          [42]byte             // offset: 0, size: 42 bytes
	UpInfo                           [42]byte             // offset: 42, size: 42 bytes
}

// PROTO_NC_HOLY_PROMISE_DB_WITHDRAW_CEN_REWARD_ACK (size = 16 bytes)
type PROTO_NC_HOLY_PROMISE_DB_WITHDRAW_CEN_REWARD_ACK_DATA struct {
	Header                           NETPACKETZONEHEADER  // offset: 0, size: 6 bytes
	NError                           uint16               // offset: 6, size: 2 bytes
	NMoney                           uint64               // offset: 8, size: 8 bytes
}

// PROTO_NC_HOLY_PROMISE_DB_WITHDRAW_CEN_REWARD_REQ (size = 6 bytes)
type PROTO_NC_HOLY_PROMISE_DB_WITHDRAW_CEN_REWARD_REQ_DATA struct {
	Header                           NETPACKETZONEHEADER  // offset: 0, size: 6 bytes
}

// PROTO_NC_HOLY_PROMISE_DEL_CMD (size = 21 bytes)
type PROTO_NC_HOLY_PROMISE_DEL_CMD_DATA struct {
	CharID                           Name5                // offset: 0, size: 20 bytes
	NDelCmdType                      uint8                // offset: 20, size: 1 bytes
}

// PROTO_NC_HOLY_PROMISE_DEL_DOWN_ACK (size = 22 bytes)
type PROTO_NC_HOLY_PROMISE_DEL_DOWN_ACK_DATA struct {
	DownCharID                       Name5                // offset: 0, size: 20 bytes
	Error                            uint16               // offset: 20, size: 2 bytes
}

// PROTO_NC_HOLY_PROMISE_DEL_DOWN_REQ (size = 20 bytes)
type PROTO_NC_HOLY_PROMISE_DEL_DOWN_REQ_DATA struct {
	DownCharID                       Name5                // offset: 0, size: 20 bytes
}

// PROTO_NC_HOLY_PROMISE_DEL_UP_ACK (size = 3 bytes)
type PROTO_NC_HOLY_PROMISE_DEL_UP_ACK_DATA struct {
	NDelCmdType                      uint8                // offset: 0, size: 1 bytes
	Error                            uint16               // offset: 1, size: 2 bytes
}

// PROTO_NC_HOLY_PROMISE_DEL_UP_REQ (size = 1 bytes)
type PROTO_NC_HOLY_PROMISE_DEL_UP_REQ_DATA struct {}

// PROTO_NC_HOLY_PROMISE_GET_CEN_REWARD_ACK (size = 10 bytes)
type PROTO_NC_HOLY_PROMISE_GET_CEN_REWARD_ACK_DATA struct {
	NError                           uint16               // offset: 0, size: 2 bytes
	NMoney                           uint64               // offset: 2, size: 8 bytes
}

// PROTO_NC_HOLY_PROMISE_LEVEL_CMD (size = 21 bytes)
type PROTO_NC_HOLY_PROMISE_LEVEL_CMD_DATA struct {
	CharID                           Name5                // offset: 0, size: 20 bytes
	Level                            uint8                // offset: 20, size: 1 bytes
}

// PROTO_NC_HOLY_PROMISE_LIST_CMD (size = 29 bytes)
type PROTO_NC_HOLY_PROMISE_LIST_CMD_DATA struct {
	UpInfo                           [26]byte             // offset: 0, size: 26 bytes
	NPart                            uint8                // offset: 26, size: 1 bytes
	MemberCount                      uint16               // offset: 27, size: 2 bytes
	MemberInfo                       [0]byte              // offset: 29, flexible array member
}

// PROTO_NC_HOLY_PROMISE_LOGIN_CMD (size = 20 bytes)
type PROTO_NC_HOLY_PROMISE_LOGIN_CMD_DATA struct {
	CharID                           Name5                // offset: 0, size: 20 bytes
}

// PROTO_NC_HOLY_PROMISE_LOGOUT_CMD (size = 20 bytes)
type PROTO_NC_HOLY_PROMISE_LOGOUT_CMD_DATA struct {
	CharID                           Name5                // offset: 0, size: 20 bytes
}

// PROTO_NC_HOLY_PROMISE_MYUPPER_ACK (size = 10 bytes)
type PROTO_NC_HOLY_PROMISE_MYUPPER_ACK_DATA struct {
	Header                           NETPACKETZONEHEADER  // offset: 0, size: 6 bytes
	NUpCharNo                        uint32               // offset: 6, size: 4 bytes
}

// PROTO_NC_HOLY_PROMISE_MYUPPER_REQ (size = 6 bytes)
type PROTO_NC_HOLY_PROMISE_MYUPPER_REQ_DATA struct {
	Header                           NETPACKETZONEHEADER  // offset: 0, size: 6 bytes
}

// PROTO_NC_HOLY_PROMISE_MY_UP_ZONE (size = 8 bytes)
type PROTO_NC_HOLY_PROMISE_MY_UP_ZONE_DATA struct {
	NCharNo                          uint32               // offset: 0, size: 4 bytes
	NUpCharNo                        uint32               // offset: 4, size: 4 bytes
}

// PROTO_NC_HOLY_PROMISE_REWARD_ITEM_CMD (size = 1 bytes)
type PROTO_NC_HOLY_PROMISE_REWARD_ITEM_CMD_DATA struct {
	NNumOfItems                      uint8                // offset: 0, size: 1 bytes
	RewardList                       [0]byte              // offset: 1, flexible array member
}

// PROTO_NC_HOLY_PROMISE_REWARD_MONEY_CMD (size = 28 bytes)
type PROTO_NC_HOLY_PROMISE_REWARD_MONEY_CMD_DATA struct {
	MemberCharID                     Name5                // offset: 0, size: 20 bytes
	NMoney                           uint64               // offset: 20, size: 8 bytes
}

// PROTO_NC_HOLY_PROMISE_SET_UP_ACK (size = 68 bytes)
type PROTO_NC_HOLY_PROMISE_SET_UP_ACK_DATA struct {
	Error                            uint16               // offset: 0, size: 2 bytes
	UpInfo                           [26]byte             // offset: 2, size: 26 bytes
	ResetableDateTime                int32                // offset: 28, size: 4 bytes
	Tm_ResetableDateTime             [36]byte             // offset: 32, size: 36 bytes
}

// PROTO_NC_HOLY_PROMISE_SET_UP_CONFIRM_ACK (size = 41 bytes)
type PROTO_NC_HOLY_PROMISE_SET_UP_CONFIRM_ACK_DATA struct {
	CharID                           Name5                // offset: 0, size: 20 bytes
	UpCharID                         Name5                // offset: 20, size: 20 bytes
	BAccept                          uint8                // offset: 40, size: 1 bytes
}

// PROTO_NC_HOLY_PROMISE_SET_UP_CONFIRM_ING (size = 20 bytes)
type PROTO_NC_HOLY_PROMISE_SET_UP_CONFIRM_ING_DATA struct {
	UpCharID                         Name5                // offset: 0, size: 20 bytes
}

// PROTO_NC_HOLY_PROMISE_SET_UP_CONFIRM_REQ (size = 40 bytes)
type PROTO_NC_HOLY_PROMISE_SET_UP_CONFIRM_REQ_DATA struct {
	CharID                           Name5                // offset: 0, size: 20 bytes
	UpCharID                         Name5                // offset: 20, size: 20 bytes
}

// PROTO_NC_HOLY_PROMISE_SET_UP_REQ (size = 40 bytes)
type PROTO_NC_HOLY_PROMISE_SET_UP_REQ_DATA struct {
	CharID                           Name5                // offset: 0, size: 20 bytes
	UpCharID                         Name5                // offset: 20, size: 20 bytes
}

// PROTO_NC_HOLY_PROMISE_WITHDRAW_CEN_REWARD_ACK (size = 10 bytes)
type PROTO_NC_HOLY_PROMISE_WITHDRAW_CEN_REWARD_ACK_DATA struct {
	NError                           uint16               // offset: 0, size: 2 bytes
	NMoney                           uint64               // offset: 2, size: 8 bytes
}

// ============================================================================
// Packet Builders Oficiales para Holy Promise (Dept 37)
// ============================================================================

// HolyPromiseUpInfo modela PROTO_HOLY_PROMISE_INFO (26 bytes) para SET_UP_ACK.
type HolyPromiseUpInfo struct {
	PromiseCharID string
	LogonInfo     uint32
	Level         byte
	Flags         byte
}

func New_PROTO_NC_HOLY_PROMISE_SET_UP_ACK(errCode uint16, upInfo ...HolyPromiseUpInfo) *PacketWriter {
	pw := NewPacketWriter(PROTO_NC_HOLY_PROMISE_SET_UP_ACK)
	pw.WriteUint16(errCode)
	var info HolyPromiseUpInfo
	if len(upInfo) > 0 {
		info = upInfo[0]
	}
	pw.WriteString(info.PromiseCharID, 20)
	pw.WriteUint32(info.LogonInfo)
	pw.WriteByte(info.Level)
	pw.WriteByte(info.Flags)
	pw.WriteInt32(0) // ResetableDateTime
	pw.WriteBytes(make([]byte, 36))
	return pw
}

func New_PROTO_NC_HOLY_PROMISE_SET_UP_CONFIRM_REQ(charID, upCharID string) *PacketWriter {
	pw := NewPacketWriter(PROTO_NC_HOLY_PROMISE_SET_UP_CONFIRM_REQ)
	pw.WriteString(charID, 20)
	pw.WriteString(upCharID, 20)
	return pw
}

func New_PROTO_NC_HOLY_PROMISE_SET_UP_CONFIRM_ACK(charID, upCharID string, accept byte) *PacketWriter {
	pw := NewPacketWriter(PROTO_NC_HOLY_PROMISE_SET_UP_CONFIRM_ACK)
	pw.WriteString(charID, 20)
	pw.WriteString(upCharID, 20)
	pw.WriteByte(accept)
	return pw
}

func New_PROTO_NC_HOLY_PROMISE_DEL_UP_ACK(delCmdType byte, errCode uint16) *PacketWriter {
	pw := NewPacketWriter(PROTO_NC_HOLY_PROMISE_DEL_UP_ACK)
	pw.WriteByte(delCmdType)
	pw.WriteUint16(errCode)
	return pw
}

func New_PROTO_NC_HOLY_PROMISE_DEL_DOWN_ACK(downCharID string, errCode uint16) *PacketWriter {
	pw := NewPacketWriter(PROTO_NC_HOLY_PROMISE_DEL_DOWN_ACK)
	pw.WriteString(downCharID, 20)
	pw.WriteUint16(errCode)
	return pw
}

func New_PROTO_NC_HOLY_PROMISE_DEL_CMD(charID string, delCmdType byte) *PacketWriter {
	pw := NewPacketWriter(PROTO_NC_HOLY_PROMISE_DEL_CMD)
	pw.WriteString(charID, 20)
	pw.WriteByte(delCmdType)
	return pw
}

func writeHolyPromiseInfo(pw *PacketWriter, info HolyPromiseUpInfo) {
	pw.WriteString(info.PromiseCharID, 20)
	pw.WriteUint32(info.LogonInfo)
	pw.WriteByte(info.Level)
	pw.WriteByte(info.Flags)
	pw.WriteInt32(0) // ResetableDateTime
	pw.WriteBytes(make([]byte, 36))
}

// New_PROTO_NC_HOLY_PROMISE_LIST_CMD envía la lista oficial de maestro y aprendices (OpCode 0x9414).
func New_PROTO_NC_HOLY_PROMISE_LIST_CMD(upInfo HolyPromiseUpInfo, part byte, members []HolyPromiseUpInfo) *PacketWriter {
	pw := NewPacketWriter(PROTO_NC_HOLY_PROMISE_LIST_CMD)
	writeHolyPromiseInfo(pw, upInfo)
	pw.WriteByte(part)
	pw.WriteUint16(uint16(len(members)))
	for _, m := range members {
		writeHolyPromiseInfo(pw, m)
	}
	return pw
}

// New_PROTO_NC_HOLY_PROMISE_ADD_CMD notifica al maestro la incorporación de un nuevo aprendiz (OpCode 0x9415).
func New_PROTO_NC_HOLY_PROMISE_ADD_CMD(member HolyPromiseUpInfo) *PacketWriter {
	pw := NewPacketWriter(PROTO_NC_HOLY_PROMISE_ADD_CMD)
	writeHolyPromiseInfo(pw, member)
	return pw
}

// New_PROTO_NC_HOLY_PROMISE_LOGIN_CMD notifica conexión de maestro/aprendiz (OpCode 0x9416).
func New_PROTO_NC_HOLY_PROMISE_LOGIN_CMD(charID string) *PacketWriter {
	pw := NewPacketWriter(PROTO_NC_HOLY_PROMISE_LOGIN_CMD)
	pw.WriteString(charID, 20)
	return pw
}

// New_PROTO_NC_HOLY_PROMISE_LOGOUT_CMD notifica desconexión de maestro/aprendiz (OpCode 0x9417).
func New_PROTO_NC_HOLY_PROMISE_LOGOUT_CMD(charID string) *PacketWriter {
	pw := NewPacketWriter(PROTO_NC_HOLY_PROMISE_LOGOUT_CMD)
	pw.WriteString(charID, 20)
	return pw
}

// New_PROTO_NC_HOLY_PROMISE_LEVEL_CMD notifica subida de nivel de maestro/aprendiz (OpCode 0x9419).
func New_PROTO_NC_HOLY_PROMISE_LEVEL_CMD(charID string, level byte) *PacketWriter {
	pw := NewPacketWriter(PROTO_NC_HOLY_PROMISE_LEVEL_CMD)
	pw.WriteString(charID, 20)
	pw.WriteByte(level)
	return pw
}

// HolyPromiseRewardItemEntry modela un ítem otorgado en PROTO_NC_HOLY_PROMISE_REWARD_ITEM_CMD (0x941A).
type HolyPromiseRewardItemEntry struct {
	ItemID  uint16
	Lot     uint16
	Upgrade byte
}

// New_PROTO_NC_HOLY_PROMISE_REWARD_ITEM_CMD notifica ítems de recompensa de HolyPromiseReward.shn (OpCode 0x941A).
func New_PROTO_NC_HOLY_PROMISE_REWARD_ITEM_CMD(items []HolyPromiseRewardItemEntry) *PacketWriter {
	pw := NewPacketWriter(PROTO_NC_HOLY_PROMISE_REWARD_ITEM_CMD)
	pw.WriteByte(byte(len(items)))
	for _, it := range items {
		pw.WriteUint16(it.ItemID)
		pw.WriteUint16(it.Lot)
		pw.WriteByte(it.Upgrade)
	}
	return pw
}

// New_PROTO_NC_HOLY_PROMISE_REWARD_MONEY_CMD notifica recompensa de dinero (OpCode 0x941B).
func New_PROTO_NC_HOLY_PROMISE_REWARD_MONEY_CMD(money uint64) *PacketWriter {
	pw := NewPacketWriter(PROTO_NC_HOLY_PROMISE_REWARD_MONEY_CMD)
	pw.WriteUint64(money)
	return pw
}

// New_PROTO_NC_HOLY_PROMISE_CLIENT_GET_REMAIN_MONEY_CMD informa el saldo de Cen acumulado (OpCode 0x9445).
func New_PROTO_NC_HOLY_PROMISE_CLIENT_GET_REMAIN_MONEY_CMD(remainMoney uint64) *PacketWriter {
	pw := NewPacketWriter(PROTO_NC_HOLY_PROMISE_CLIENT_GET_REMAIN_MONEY_CMD)
	pw.WriteUint64(remainMoney)
	return pw
}
