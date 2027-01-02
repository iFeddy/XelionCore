package database

import (
	"database/sql"
	"fmt"
	"time"
)

// CreateGuild crea un nuevo gremio oficial invocando p_Guild_Make.
func (r *MySQLCharacterRepository) CreateGuild(masterCharID int, name, password string, guildType byte) (int, error) {
	var guildID int
	err := r.db.QueryRow(
		"CALL p_Guild_Make(?, ?, 30, ?, ?, 0, 65535, @out_nNo)",
		name, password, guildType, masterCharID,
	).Scan(&guildID)
	if err != nil {
		return 0, fmt.Errorf("error calling p_Guild_Make: %w", err)
	}
	if guildID <= 0 {
		return 0, fmt.Errorf("p_Guild_Make failed with code %d", guildID)
	}
	return guildID, nil
}

// GetGuild recupera el registro oficial de tGuild invocando p_Guild_Get.
func (r *MySQLCharacterRepository) GetGuild(guildID int) (*GuildData, error) {
	rows, err := r.db.Query("CALL p_Guild_Get(?)", guildID)
	if err != nil {
		return nil, fmt.Errorf("error calling p_Guild_Get(%d): %w", guildID, err)
	}
	defer rows.Close()

	if !rows.Next() {
		return nil, fmt.Errorf("guild %d not found", guildID)
	}

	g := &GuildData{ID: guildID}
	var (
		sName, sPassword                                                                             string
		nMaxMembers                                                                                  uint16
		nMoney                                                                                       uint64
		nType, nGrade                                                                                byte
		nFame                                                                                        uint32
		nStoneLevel                                                                                  uint16
		nExp                                                                                         uint64
		dCreateDate                                                                                  time.Time
		dWarRequestDate, dWarStartDate, dWarEndDate                                                  sql.NullTime
		nWarEnemy, nWarWinCount, nWarLoseCount, nWarDrawCount, nDismissStatus                        int
		dDismissDate, dNotifyDate                                                                    sql.NullTime
		sNotifyCharID, sNotify, sIntro                                                               string
	)

	err = rows.Scan(
		&sName, &sPassword, &nMaxMembers, &nMoney, &nType, &nGrade, &nFame, &nStoneLevel, &nExp,
		&dCreateDate, &dWarRequestDate, &dWarStartDate, &dWarEndDate, &nWarEnemy, &nWarWinCount,
		&nWarLoseCount, &nWarDrawCount, &nDismissStatus, &dDismissDate, &dNotifyDate,
		&sNotifyCharID, &sNotify, &sIntro,
	)
	if err != nil {
		return nil, fmt.Errorf("error scanning guild data: %w", err)
	}

	g.Name = sName
	g.Password = sPassword
	g.MaxMembers = nMaxMembers
	g.Money = nMoney
	g.Type = nType
	g.Grade = nGrade
	g.Fame = nFame
	g.StoneLevel = nStoneLevel
	g.Exp = nExp
	g.CreateDate = dCreateDate
	if dWarRequestDate.Valid {
		g.WarRequestDate = dWarRequestDate.Time
	}
	if dWarStartDate.Valid {
		g.WarStartDate = dWarStartDate.Time
	}
	if dWarEndDate.Valid {
		g.WarEndDate = dWarEndDate.Time
	}
	g.WarEnemy = nWarEnemy
	g.WarWinCount = nWarWinCount
	g.WarLoseCount = nWarLoseCount
	g.WarDrawCount = nWarDrawCount
	g.DismissStatus = byte(nDismissStatus)
	if dDismissDate.Valid {
		g.DismissDate = dDismissDate.Time
	}
	if dNotifyDate.Valid {
		g.NotifyDate = dNotifyDate.Time
	}
	g.NotifyCharID = sNotifyCharID
	g.Notify = sNotify
	g.Intro = sIntro

	return g, nil
}

// GetGuildByCharID consulta la membresía de un personaje invocando p_Guild_GetMyNo.
func (r *MySQLCharacterRepository) GetGuildByCharID(charID int) (*GuildData, *GuildMemberData, error) {
	var guildNo int
	err := r.db.QueryRow("CALL p_Guild_GetMyNo(?, @out_nNo)", charID).Scan(&guildNo)
	if err != nil || guildNo <= 0 {
		return nil, nil, nil
	}

	g, err := r.GetGuild(guildNo)
	if err != nil {
		return nil, nil, err
	}

	members, err := r.GetGuildMembers(guildNo)
	if err != nil {
		return g, nil, nil
	}

	for _, m := range members {
		if m.CharID == charID {
			return g, m, nil
		}
	}
	return g, nil, nil
}

// GetGuildMembers recupera los miembros del gremio invocando p_Guild_Member_GetAll.
func (r *MySQLCharacterRepository) GetGuildMembers(guildID int) ([]*GuildMemberData, error) {
	rows, err := r.db.Query("CALL p_Guild_Member_GetAll(?)", guildID)
	if err != nil {
		return nil, fmt.Errorf("error calling p_Guild_Member_GetAll(%d): %w", guildID, err)
	}
	defer rows.Close()

	var members []*GuildMemberData
	for rows.Next() {
		m := &GuildMemberData{GuildID: guildID}
		var charNo int
		var joinDate time.Time
		var grade byte
		var flags int
		var expRatio int16
		var intro, charName, loginZone string
		var class, level byte
		var lastLogin sql.NullTime

		err := rows.Scan(
			&charNo, &joinDate, &grade, &flags, &expRatio, &intro,
			&charName, &class, &level, &loginZone, &lastLogin,
		)
		if err == nil {
			m.CharID = charNo
			m.JoinDate = joinDate
			m.Grade = grade
			m.Flags = flags
			m.ExpRatio = expRatio
			m.Intro = intro
			m.CharName = charName
			m.Class = class
			m.Level = level
			m.Map = loginZone
			if lastLogin.Valid {
				m.LastLogin = lastLogin.Time
			}
			members = append(members, m)
		}
	}
	return members, nil
}

// GetAllGuilds lista todos los gremios registrados invocando p_Guild_GetListDetail.
func (r *MySQLCharacterRepository) GetAllGuilds() ([]*GuildListItem, error) {
	rows, err := r.db.Query("CALL p_Guild_GetListDetail()")
	if err != nil {
		return nil, fmt.Errorf("error calling p_Guild_GetListDetail: %w", err)
	}
	defer rows.Close()

	var list []*GuildListItem
	for rows.Next() {
		item := &GuildListItem{}
		if err := rows.Scan(&item.ID, &item.Name, &item.MaxMembers, &item.Type, &item.Grade, &item.Fame, &item.Exp); err == nil {
			item.GuildID = uint32(item.ID)
			item.GuildName = item.Name
			list = append(list, item)
		}
	}
	_ = rows.Close()
	for _, item := range list {
		if mbrs, mErr := r.GetGuildMembers(item.ID); mErr == nil {
			item.MemberCount = uint16(len(mbrs))
			for _, m := range mbrs {
				if m.Grade == 0 {
					item.MasterCharName = m.CharName
					break
				}
			}
		}
	}
	return list, nil
}

// AddGuildMember añade un nuevo integrante al gremio invocando p_Guild_Member_Join.
func (r *MySQLCharacterRepository) AddGuildMember(guildID, charID int, grade byte) error {
	var ret int
	err := r.db.QueryRow("CALL p_Guild_Member_Join(?, ?, ?, @out_nRet)", guildID, charID, grade).Scan(&ret)
	if err != nil {
		return fmt.Errorf("error calling p_Guild_Member_Join: %w", err)
	}
	return nil
}

// RemoveGuildMember expulsa o da de baja a un integrante invocando p_Guild_Member_Leave.
func (r *MySQLCharacterRepository) RemoveGuildMember(guildID, charID int) error {
	var ret int
	err := r.db.QueryRow("CALL p_Guild_Member_Leave(?, ?, @out_nRet)", guildID, charID).Scan(&ret)
	if err != nil {
		return fmt.Errorf("error calling p_Guild_Member_Leave: %w", err)
	}
	return nil
}

// SetGuildMemberGrade cambia el rango de un integrante en el gremio invocando p_Guild_Member_SetGrade.
func (r *MySQLCharacterRepository) SetGuildMemberGrade(guildID, charID int, grade byte) error {
	var ret int
	err := r.db.QueryRow("CALL p_Guild_Member_SetGrade(?, ?, ?, @out_nRet)", guildID, charID, grade).Scan(&ret)
	if err != nil {
		return fmt.Errorf("error calling p_Guild_Member_SetGrade: %w", err)
	}
	return nil
}

// SetGuildNotify actualiza la notificación del tablero del gremio invocando p_Guild_SetNotify.
func (r *MySQLCharacterRepository) SetGuildNotify(guildID int, charName, notify string) error {
	var ret int
	err := r.db.QueryRow("CALL p_Guild_SetNotify(?, ?, ?, @out_nRet)", guildID, charName, notify).Scan(&ret)
	if err != nil {
		return fmt.Errorf("error calling p_Guild_SetNotify: %w", err)
	}
	return nil
}

// DismissGuild disuelve un gremio invocando p_Guild_Delete.
func (r *MySQLCharacterRepository) DismissGuild(guildID int) error {
	var ret int
	err := r.db.QueryRow("CALL p_Guild_Delete(?, @out_nRet)", guildID).Scan(&ret)
	if err != nil {
		return fmt.Errorf("error calling p_Guild_Delete(%d): %w", guildID, err)
	}
	return nil
}

// SetGuildMoney actualiza los fondos del gremio invocando p_Guild_SetMoney.
func (r *MySQLCharacterRepository) SetGuildMoney(guildID int, money uint64) error {
	var ret int
	err := r.db.QueryRow("CALL p_Guild_SetMoney(?, ?, @out_nRet)", guildID, money).Scan(&ret)
	if err != nil {
		return fmt.Errorf("error calling p_Guild_SetMoney: %w", err)
	}
	return nil
}

// SetGuildGrade actualiza el rango del gremio invocando p_Guild_SetGrade.
func (r *MySQLCharacterRepository) SetGuildGrade(guildID int, grade byte) error {
	var ret int
	err := r.db.QueryRow("CALL p_Guild_SetGrade(?, ?, @out_nRet)", guildID, grade).Scan(&ret)
	if err != nil {
		return fmt.Errorf("error calling p_Guild_SetGrade: %w", err)
	}
	return nil
}

// GetGuildToken consulta los tokens del gremio invocando usp_Guild_GetToken.
func (r *MySQLCharacterRepository) GetGuildToken(guildID int) (int, error) {
	var token, ret int
	err := r.db.QueryRow("CALL usp_Guild_GetToken(?, @out_nToken, @out_nRet)", guildID).Scan(&token, &ret)
	if err != nil {
		return 0, fmt.Errorf("error calling usp_Guild_GetToken(%d): %w", guildID, err)
	}
	return token, nil
}

// SetGuildToken actualiza los tokens del gremio invocando usp_Guild_SetToken.
func (r *MySQLCharacterRepository) SetGuildToken(guildID int, token int) error {
	var ret int
	err := r.db.QueryRow("CALL usp_Guild_SetToken(?, ?, @out_nRet)", guildID, token).Scan(&ret)
	if err != nil {
		return fmt.Errorf("error calling usp_Guild_SetToken: %w", err)
	}
	return nil
}

// GetGuildHistory recupera el historial de eventos del gremio invocando usp_Guild_getHistoryList.
func (r *MySQLCharacterRepository) GetGuildHistory(guildID int) ([]*GuildHistoryData, error) {
	rows, err := r.db.Query("CALL usp_Guild_getHistoryList(?, 50, @out_nRet)", guildID)
	if err != nil {
		return nil, fmt.Errorf("error calling usp_Guild_getHistoryList(%d): %w", guildID, err)
	}
	defer rows.Close()

	var history []*GuildHistoryData
	for rows.Next() {
		h := &GuildHistoryData{}
		var action int
		var date time.Time
		if err := rows.Scan(&h.Text, &action, &date); err == nil {
			h.HistoryType = byte(action)
			history = append(history, h)
		}
	}
	return history, nil
}

// AddGuildHistory registra un nuevo evento en el historial del gremio invocando usp_Guild_setHistory.
func (r *MySQLCharacterRepository) AddGuildHistory(guildID int, historyType byte, param1, param2 int, text string) error {
	var ret int
	err := r.db.QueryRow("CALL usp_Guild_setHistory(?, ?, ?, ?, @out_nRet)", guildID, param1, text, historyType).Scan(&ret)
	if err != nil {
		return fmt.Errorf("error calling usp_Guild_setHistory: %w", err)
	}
	return nil
}

// CreateGuildAcademy funda la academia de un gremio invocando usp_GuildAcademy_setAcademy.
func (r *MySQLCharacterRepository) CreateGuildAcademy(guildID, masterCharID int) error {
	var ret int
	err := r.db.QueryRow("CALL usp_GuildAcademy_setAcademy(?, ?, 50, @out_nRet)", guildID, masterCharID).Scan(&ret)
	if err != nil {
		return fmt.Errorf("error calling usp_GuildAcademy_setAcademy: %w", err)
	}
	return nil
}

// GetGuildAcademy consulta los datos reales de la academia del gremio desde tGuildAcademy.
func (r *MySQLCharacterRepository) GetGuildAcademy(guildID int) (*GuildAcademyData, error) {
	acad := &GuildAcademyData{
		GuildID:   guildID,
		MaxMember: 50,
	}
	var (
		masterNo             sql.NullInt64
		masterName           sql.NullString
		maxMem               sql.NullInt64
		point                sql.NullInt64
		intro, notify        sql.NullString
		notifyDate, buffTime sql.NullTime
	)
	err := r.db.QueryRow(
		`SELECT A.nMasterCharNo, IFNULL(C.sID,''), A.nMaxMember, A.nPoint, IFNULL(A.sIntro,''), IFNULL(A.sNotify,''), A.dNotifyDate, A.dBuffEndTime
		 FROM tGuildAcademy A LEFT JOIN tCharacter C ON C.nCharNo = A.nMasterCharNo
		 WHERE A.nNo = ?`, guildID,
	).Scan(&masterNo, &masterName, &maxMem, &point, &intro, &notify, &notifyDate, &buffTime)
	if err != nil {
		if err == sql.ErrNoRows {
			return nil, nil
		}
		return acad, nil
	}
	if masterNo.Valid {
		acad.MasterChar = int(masterNo.Int64)
	}
	if masterName.Valid {
		acad.MasterCharName = masterName.String
		acad.NotifyCharID = masterName.String
	}
	if maxMem.Valid && maxMem.Int64 > 0 {
		acad.MaxMember = uint16(maxMem.Int64)
	}
	if point.Valid && point.Int64 > 0 {
		acad.Point = uint32(point.Int64)
	}
	if intro.Valid {
		acad.Intro = intro.String
	}
	if notify.Valid {
		acad.Notify = notify.String
	}
	if notifyDate.Valid {
		acad.NotifyDate = notifyDate.Time
	}
	if buffTime.Valid {
		acad.BuffEndTime = buffTime.Time
	}
	return acad, nil
}

// GetAcademyByCharID recupera la membresía de academia de un avatar invocando usp_GuildAcademy_getGuildNo.
func (r *MySQLCharacterRepository) GetAcademyByCharID(charID int) (*GuildAcademyData, *GuildAcademyMemberData, error) {
	rows, err := r.db.Query("CALL usp_GuildAcademy_getGuildNo(?, @out_nRet)", charID)
	if err != nil {
		return nil, nil, nil
	}
	defer rows.Close()

	var guildNo int
	if rows.Next() {
		_ = rows.Scan(&guildNo)
	}
	_ = rows.Close()

	if guildNo <= 0 {
		return nil, nil, nil
	}

	members, err := r.GetAcademyMembers(guildNo)
	if err != nil {
		return &GuildAcademyData{GuildID: guildNo}, nil, nil
	}

	for _, m := range members {
		if m.CharID == charID {
			return &GuildAcademyData{GuildID: guildNo}, m, nil
		}
	}
	return &GuildAcademyData{GuildID: guildNo}, nil, nil
}

// GetAcademyMembers recupera los novatos y miembros de la academia invocando usp_GuildAcademy_getMemberList.
func (r *MySQLCharacterRepository) GetAcademyMembers(guildID int) ([]*GuildAcademyMemberData, error) {
	rows, err := r.db.Query("CALL usp_GuildAcademy_getMemberList(?, @out_nRet)", guildID)
	if err != nil {
		return nil, fmt.Errorf("error calling usp_GuildAcademy_getMemberList(%d): %w", guildID, err)
	}
	defer rows.Close()

	var members []*GuildAcademyMemberData
	for rows.Next() {
		m := &GuildAcademyMemberData{GuildID: guildID}
		var charNo int
		var joinLevel byte
		var joinDate time.Time
		var grade byte
		var intro string
		var chatBanTime int
		var charName, loginZone string
		var level, class byte
		var lastLogin sql.NullTime

		err := rows.Scan(
			&charNo, &joinLevel, &joinDate, &grade, &intro, &chatBanTime,
			&charName, &level, &loginZone, &lastLogin, &class,
		)
		if err == nil {
			m.CharID = charNo
			m.JoinLevel = joinLevel
			m.JoinDate = joinDate
			m.Grade = grade
			m.CharName = charName
			m.Level = level
			m.Class = class
			m.Map = loginZone
			if lastLogin.Valid {
				m.LastLogin = lastLogin.Time
			}
			members = append(members, m)
		}
	}
	return members, nil
}

// AddAcademyMember registra el ingreso de un novato a la academia invocando usp_GuildAcademy_setMember.
func (r *MySQLCharacterRepository) AddAcademyMember(guildID, charID int, joinLevel byte) error {
	var ret int
	err := r.db.QueryRow("CALL usp_GuildAcademy_setMember(?, ?, NOW(), 0, @out_nRet)", guildID, charID).Scan(&ret)
	if err != nil {
		return fmt.Errorf("error calling usp_GuildAcademy_setMember: %w", err)
	}
	if ret != 0 {
		return fmt.Errorf("usp_GuildAcademy_setMember failed with code %d", ret)
	}
	return nil
}

// RemoveAcademyMember remueve a un miembro de la academia invocando usp_GuildAcademy_delMember.
func (r *MySQLCharacterRepository) RemoveAcademyMember(guildID, charID int) error {
	var ret int
	err := r.db.QueryRow("CALL usp_GuildAcademy_delMember(?, ?, @out_nRet)", guildID, charID).Scan(&ret)
	if err != nil {
		return fmt.Errorf("error calling usp_GuildAcademy_delMember: %w", err)
	}
	if ret != 0 {
		return fmt.Errorf("usp_GuildAcademy_delMember failed with code %d", ret)
	}
	return nil
}

// SetAcademyNotify actualiza la notificación de la academia invocando usp_GuildAcademy_setNotify.
func (r *MySQLCharacterRepository) SetAcademyNotify(guildID int, charName, notify string) error {
	var ret int
	err := r.db.QueryRow("CALL usp_GuildAcademy_setNotify(?, ?, @out_nRet)", guildID, notify).Scan(&ret)
	if err != nil {
		return fmt.Errorf("error calling usp_GuildAcademy_setNotify: %w", err)
	}
	return nil
}

// SetAcademyChatBan aplica silencio temporal en chat de academia invocando usp_GuildAcademy_setChatBanTime.
func (r *MySQLCharacterRepository) SetAcademyChatBan(guildID, charID int, banMinutes int) error {
	var ret int
	err := r.db.QueryRow("CALL usp_GuildAcademy_setChatBanTime(?, ?, ?, @out_nRet)", guildID, charID, banMinutes).Scan(&ret)
	if err != nil {
		return fmt.Errorf("error calling usp_GuildAcademy_setChatBanTime: %w", err)
	}
	return nil
}

// SetAcademyGraduate gradúa a un miembro de la academia invocando usp_GuildAcademy_setGraduate.
func (r *MySQLCharacterRepository) SetAcademyGraduate(guildID, charID int) error {
	name := fmt.Sprintf("Char%d", charID)
	var classVal byte = 1
	if ch, err := r.GetCharacterByID(charID); err == nil && ch != nil {
		if ch.Name != "" {
			name = ch.Name
		}
		if ch.Job != 0 {
			classVal = ch.Job
		}
	}
	var ret int
	err := r.db.QueryRow("CALL usp_GuildAcademy_setGraduate(?, ?, ?, ?, 60, @out_nRet)", guildID, charID, name, classVal).Scan(&ret)
	if err != nil {
		return fmt.Errorf("error calling usp_GuildAcademy_setGraduate: %w", err)
	}
	if ret != 0 {
		return fmt.Errorf("usp_GuildAcademy_setGraduate failed with code %d", ret)
	}
	return nil
}

// GetAcademyGraduates recupera los IDs de graduados invocando usp_GuildAcademy_getGraduateList.
func (r *MySQLCharacterRepository) GetAcademyGraduates(guildID int) ([]int, error) {
	detailed, err := r.GetAcademyGraduatesDetailed(guildID)
	if err != nil {
		return nil, err
	}
	var grads []int
	for _, g := range detailed {
		if ch, cErr := r.GetCharacterByName(g.CharName); cErr == nil && ch != nil {
			grads = append(grads, ch.ID)
		}
	}
	return grads, nil
}

// GetAcademyGraduatesDetailed recupera las filas completas de usp_GuildAcademy_getGraduateList sin perder datos.
func (r *MySQLCharacterRepository) GetAcademyGraduatesDetailed(guildID int) ([]*AcademyGraduateData, error) {
	rows, err := r.db.Query("CALL usp_GuildAcademy_getGraduateList(?, @out_nRet)", guildID)
	if err != nil {
		return nil, fmt.Errorf("error calling usp_GuildAcademy_getGraduateList(%d): %w", guildID, err)
	}
	defer rows.Close()

	var grads []*AcademyGraduateData
	for rows.Next() {
		var sID string
		var nClass, nJoinLevel, nGradLevel int
		var dJoinDate, dGradDate time.Time
		if err := rows.Scan(&sID, &nClass, &nJoinLevel, &dJoinDate, &nGradLevel, &dGradDate); err == nil {
			grads = append(grads, &AcademyGraduateData{
				CharName:      sID,
				Class:         byte(nClass),
				JoinLevel:     byte(nJoinLevel),
				JoinDate:      dJoinDate,
				GraduateLevel: byte(nGradLevel),
				GraduateDate:  dGradDate,
			})
		}
	}
	return grads, nil
}

// GetGuildTournament consulta los datos de un torneo de gremios invocando p_GuildTournament_Get.
func (r *MySQLCharacterRepository) GetGuildTournament(gtNo int) (*GuildTournamentData, error) {
	rows, err := r.db.Query("CALL p_GuildTournament_Get(?)", gtNo)
	if err != nil {
		return nil, fmt.Errorf("error calling p_GuildTournament_Get(%d): %w", gtNo, err)
	}
	defer rows.Close()

	gt := &GuildTournamentData{GTNo: gtNo}
	for rows.Next() {
		var nType, nData int
		if err := rows.Scan(&nType, &nData); err == nil {
			if nType == 0 {
				gt.State = byte(nData)
			}
		}
	}
	return gt, nil
}

// GetAllGuildTournaments lista todos los torneos invocando p_GuildTournament_GetAllTournamentList.
func (r *MySQLCharacterRepository) GetAllGuildTournaments() ([]*GuildTournamentData, error) {
	rows, err := r.db.Query("CALL p_GuildTournament_GetAllTournamentList()")
	if err != nil {
		return nil, fmt.Errorf("error calling p_GuildTournament_GetAllTournamentList: %w", err)
	}
	defer rows.Close()

	var list []*GuildTournamentData
	for rows.Next() {
		var gtNo int
		if err := rows.Scan(&gtNo); err == nil {
			list = append(list, &GuildTournamentData{GTNo: gtNo})
		}
	}
	return list, nil
}

// SubGuildMoney retira Cen de la tesorería del gremio hacia un miembro vía p_Guild_MoneySub.
func (r *MySQLCharacterRepository) SubGuildMoney(guildID, memberCharNo int, amount int64) (int64, int64, error) {
	var memberMoney, totalMoney int64
	var ret int
	err := r.db.QueryRow(
		"CALL p_Guild_MoneySub(?, ?, ?, @out_nMemberMoney, @out_nTotalMoney, @out_nRet)",
		guildID, memberCharNo, amount,
	).Scan(&memberMoney, &totalMoney, &ret)
	if err != nil {
		return 0, 0, fmt.Errorf("error calling p_Guild_MoneySub: %w", err)
	}
	if ret != 0 {
		return 0, 0, fmt.Errorf("p_Guild_MoneySub failed with code %d", ret)
	}
	return memberMoney, totalMoney, nil
}

// GetAcademyMoney consulta el Cen en el almacén de recompensas de la academia vía usp_GuildAcademy_getMoney.
func (r *MySQLCharacterRepository) GetAcademyMoney(guildID int) (int64, error) {
	var money int64
	err := r.db.QueryRow("CALL usp_GuildAcademy_getMoney(?, @out_nRet)", guildID).Scan(&money)
	if err != nil {
		return 0, nil
	}
	return money, nil
}

// DepositAcademyMoney deposita Cen en el almacén de la academia vía usp_GuildAcademy_depositMoney.
func (r *MySQLCharacterRepository) DepositAcademyMoney(guildID, charNo int, amount int64) error {
	var ret int
	err := r.db.QueryRow(
		"CALL usp_GuildAcademy_depositMoney(?, ?, ?, @out_nRet)",
		guildID, charNo, amount,
	).Scan(&ret)
	if err != nil {
		return fmt.Errorf("error calling usp_GuildAcademy_depositMoney: %w", err)
	}
	if ret != 0 {
		return fmt.Errorf("usp_GuildAcademy_depositMoney failed with code %d", ret)
	}
	return nil
}

// WithdrawAcademyMoney retira Cen del almacén de la academia vía usp_GuildAcademy_withdrawMoney.
func (r *MySQLCharacterRepository) WithdrawAcademyMoney(guildID, charNo int, amount int64) error {
	var ret int
	err := r.db.QueryRow(
		"CALL usp_GuildAcademy_withdrawMoney(?, ?, ?, @out_nRet)",
		guildID, charNo, amount,
	).Scan(&ret)
	if err != nil {
		return fmt.Errorf("error calling usp_GuildAcademy_withdrawMoney: %w", err)
	}
	if ret != 0 {
		return fmt.Errorf("usp_GuildAcademy_withdrawMoney failed with code %d", ret)
	}
	return nil
}

// GetAcademyRewardsAll lista las recompensas configuradas para la academia vía usp_GuildAcademy_getRewardAll.
func (r *MySQLCharacterRepository) GetAcademyRewardsAll(guildID, typeID int) ([]*AcademyRewardData, error) {
	rows, err := r.db.Query("CALL usp_GuildAcademy_getRewardAll(?, ?, @out_nRet)", guildID, typeID)
	if err != nil {
		return nil, fmt.Errorf("error calling usp_GuildAcademy_getRewardAll: %w", err)
	}
	defer rows.Close()

	var list []*AcademyRewardData
	for rows.Next() {
		var lvl int16
		var tid byte
		var val int64
		var itemID int
		if err := rows.Scan(&lvl, &tid, &val, &itemID); err == nil {
			list = append(list, &AcademyRewardData{
				Level:  lvl,
				TypeID: tid,
				Value:  val,
				ItemID: itemID,
			})
		}
	}
	return list, nil
}

// DelAcademyReward elimina una recompensa entregada de la academia vía usp_GuildAcademy_delReward.
func (r *MySQLCharacterRepository) DelAcademyReward(guildID int, level int16, typeID byte) error {
	var ret int
	err := r.db.QueryRow(
		"CALL usp_GuildAcademy_delReward(?, ?, ?, @out_nRet)",
		guildID, level, typeID,
	).Scan(&ret)
	if err != nil {
		return fmt.Errorf("error calling usp_GuildAcademy_delReward: %w", err)
	}
	if ret != 0 {
		return fmt.Errorf("usp_GuildAcademy_delReward failed with code %d", ret)
	}
	return nil
}

// SetGuildDismiss actualiza el estado de disolución del gremio vía p_Guild_SetDismiss.
func (r *MySQLCharacterRepository) SetGuildDismiss(guildID int, status byte) error {
	var ret int
	err := r.db.QueryRow("CALL p_Guild_SetDismiss(?, ?, @out_nRet)", guildID, status).Scan(&ret)
	if err != nil {
		return fmt.Errorf("error calling p_Guild_SetDismiss: %w", err)
	}
	return nil
}

// SetGuildIntro actualiza la descripción del gremio vía p_Guild_SetIntro.
func (r *MySQLCharacterRepository) SetGuildIntro(guildID int, intro string) error {
	var ret int
	err := r.db.QueryRow("CALL p_Guild_SetIntro(?, ?, @out_nRet)", guildID, intro).Scan(&ret)
	if err != nil {
		return fmt.Errorf("error calling p_Guild_SetIntro: %w", err)
	}
	return nil
}

// SetGuildMemberIntro actualiza la presentación de un miembro vía p_Guild_Member_SetIntro.
func (r *MySQLCharacterRepository) SetGuildMemberIntro(guildID, charID int, intro string) error {
	var ret int
	err := r.db.QueryRow("CALL p_Guild_Member_SetIntro(?, ?, ?, @out_nRet)", guildID, charID, intro).Scan(&ret)
	if err != nil {
		return fmt.Errorf("error calling p_Guild_Member_SetIntro: %w", err)
	}
	return nil
}

// AddGuildMoney deposita Cen de un miembro a la tesorería del gremio vía p_Guild_MoneyAdd.
func (r *MySQLCharacterRepository) AddGuildMoney(guildID, memberCharNo int, amount int64) (int64, int64, error) {
	var memberMoney, totalMoney int64
	var ret int
	err := r.db.QueryRow(
		"CALL p_Guild_MoneyAdd(?, ?, ?, @out_nMemberMoney, @out_nTotalMoney, @out_nRet)",
		guildID, memberCharNo, amount,
	).Scan(&memberMoney, &totalMoney, &ret)
	if err != nil {
		return 0, 0, fmt.Errorf("error calling p_Guild_MoneyAdd: %w", err)
	}
	if ret != 0 {
		return 0, 0, fmt.Errorf("p_Guild_MoneyAdd failed with code %d", ret)
	}
	return memberMoney, totalMoney, nil
}

// SetGuildWar registra el rival de guerra del gremio vía p_Guild_SetWar.
func (r *MySQLCharacterRepository) SetGuildWar(guildID, enemyGuildID int) error {
	var ret int
	now := time.Now()
	end := now.Add(60 * time.Minute)
	err := r.db.QueryRow("CALL p_Guild_SetWar(?, ?, ?, ?, ?, @out_nRet)", guildID, now, now, end, enemyGuildID).Scan(&ret)
	if err != nil {
		return fmt.Errorf("error calling p_Guild_SetWar: %w", err)
	}
	return nil
}

// SetGuildWarResult registra el resultado de guerra del gremio vía p_Guild_SetWarResult.
func (r *MySQLCharacterRepository) SetGuildWarResult(guildID int, win, lose, draw int) error {
	var ret int
	err := r.db.QueryRow("CALL p_Guild_SetWarResult(?, ?, ?, ?, @out_nRet)", guildID, win, lose, draw).Scan(&ret)
	if err != nil {
		return fmt.Errorf("error calling p_Guild_SetWarResult: %w", err)
	}
	return nil
}

// GetGuildEmblem consulta el emblema del gremio vía usp_GuildEmblem_GetInfo.
func (r *MySQLCharacterRepository) GetGuildEmblem(guildID int) (*GuildEmblemData, error) {
	rows, err := r.db.Query("CALL usp_GuildEmblem_GetInfo(?)", guildID)
	if err != nil {
		return nil, fmt.Errorf("error calling usp_GuildEmblem_GetInfo: %w", err)
	}
	defer rows.Close()
	if !rows.Next() {
		return nil, nil
	}
	e := &GuildEmblemData{GuildID: guildID}
	var created, updated sql.NullTime
	if err := rows.Scan(&e.Color, &e.Icon, &created, &updated, &e.Unk); err != nil {
		return nil, err
	}
	if created.Valid {
		e.CreatedAt = created.Time
	}
	if updated.Valid {
		e.UpdatedAt = updated.Time
	}
	return e, nil
}

// SetGuildEmblem guarda el emblema del gremio vía usp_GuildEmblem_SetInfo.
func (r *MySQLCharacterRepository) SetGuildEmblem(guildID, color, icon int) error {
	var ret int
	now := time.Now()
	err := r.db.QueryRow("CALL usp_GuildEmblem_SetInfo(?, ?, ?, ?, ?, 0, @out_nRet)", guildID, color, icon, now, now).Scan(&ret)
	if err != nil {
		return fmt.Errorf("error calling usp_GuildEmblem_SetInfo: %w", err)
	}
	return nil
}

// GetAcademyRankingList consulta el ranking de academias vía usp_GuildAcademy_getRanking.
func (r *MySQLCharacterRepository) GetAcademyRankingList(count int) ([]*AcademyRankingData, error) {
	if count <= 0 {
		count = 1
	}
	rows, err := r.db.Query("CALL usp_GuildAcademy_getRanking(?, @out_nRet)", count)
	if err != nil {
		return nil, fmt.Errorf("error calling usp_GuildAcademy_getRanking: %w", err)
	}
	defer rows.Close()
	var list []*AcademyRankingData
	for rows.Next() {
		d := &AcademyRankingData{}
		var dt sql.NullTime
		if err := rows.Scan(&dt, &d.Ranking, &d.GuildID, &d.GuildName, &d.MasterCharNo, &d.MasterName, &d.Point); err == nil {
			if dt.Valid {
				d.Date = dt.Time
			}
			list = append(list, d)
		}
	}
	return list, nil
}

// SetAcademyMaster designa el director de la academia vía usp_GuildAcademy_setMaster.
func (r *MySQLCharacterRepository) SetAcademyMaster(guildID, masterCharID int) error {
	var ret int
	err := r.db.QueryRow("CALL usp_GuildAcademy_setMaster(?, ?, @out_nRet)", guildID, masterCharID).Scan(&ret)
	if err != nil {
		return fmt.Errorf("error calling usp_GuildAcademy_setMaster: %w", err)
	}
	return nil
}

// RaiseAcademyMember promueve un alumno de la academia al gremio vía usp_GuildAcademy_raiseMember.
func (r *MySQLCharacterRepository) RaiseAcademyMember(guildID, charID int, grade byte) error {
	var ret int
	err := r.db.QueryRow("CALL usp_GuildAcademy_raiseMember(?, ?, ?, @out_nRet)", guildID, charID, grade).Scan(&ret)
	if err != nil {
		return fmt.Errorf("error calling usp_GuildAcademy_raiseMember: %w", err)
	}
	if ret != 0 {
		return fmt.Errorf("usp_GuildAcademy_raiseMember failed with code %d", ret)
	}
	return nil
}

// SetAcademyReward configura una recompensa de nivel en la academia vía usp_GuildAcademy_setReward.
func (r *MySQLCharacterRepository) SetAcademyReward(guildID int, level int16, typeID byte, value int64, itemID int) error {
	var ret int
	err := r.db.QueryRow("CALL usp_GuildAcademy_setReward(?, ?, ?, ?, ?, @out_nRet)", guildID, level, typeID, value, itemID).Scan(&ret)
	if err != nil {
		return fmt.Errorf("error calling usp_GuildAcademy_setReward: %w", err)
	}
	return nil
}

// SetAcademyMemberLevelUp registra puntos de academia por level-up vía usp_GuildAcademy_setMemberLevelup.
func (r *MySQLCharacterRepository) SetAcademyMemberLevelUp(guildID, charID int, point int) error {
	var ret int
	err := r.db.QueryRow("CALL usp_GuildAcademy_setMemberLevelup(?, ?, ?, @out_nRet)", guildID, charID, point).Scan(&ret)
	if err != nil {
		return fmt.Errorf("error calling usp_GuildAcademy_setMemberLevelup: %w", err)
	}
	return nil
}

// RegisterGuildTournament inscribe un gremio en el torneo vía usp_GuildTournament_setRegist.
func (r *MySQLCharacterRepository) RegisterGuildTournament(gtNo, guildID, charNo int, money int64, limitLevel, limitMember int) error {
	var ret int
	err := r.db.QueryRow(
		"CALL usp_GuildTournament_setRegist(?, ?, ?, ?, ?, ?, @out_nRet)",
		gtNo, guildID, charNo, money, limitLevel, limitMember,
	).Scan(&ret)
	if err != nil {
		return fmt.Errorf("error calling usp_GuildTournament_setRegist: %w", err)
	}
	if ret != 0 {
		return fmt.Errorf("usp_GuildTournament_setRegist failed with code %d", ret)
	}
	return nil
}

// GetGuildTournamentRegistList lista los gremios inscritos en un torneo vía usp_GuildTournament_getRegistList.
func (r *MySQLCharacterRepository) GetGuildTournamentRegistList(gtNo int) ([]*GuildTournamentRegistData, error) {
	rows, err := r.db.Query("CALL usp_GuildTournament_getRegistList(?, @out_nRet)", gtNo)
	if err != nil {
		return nil, fmt.Errorf("error calling usp_GuildTournament_getRegistList: %w", err)
	}
	defer rows.Close()
	var list []*GuildTournamentRegistData
	for rows.Next() {
		var gNo int
		var gName string
		if err := rows.Scan(&gNo, &gName); err == nil {
			list = append(list, &GuildTournamentRegistData{
				GTNo:      gtNo,
				GuildID:   gNo,
				GuildName: gName,
			})
		}
	}
	return list, nil
}
