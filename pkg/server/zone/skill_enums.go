package zone

// Enums oficiales extraídos 1:1 del flujo TPI (LF_ENUM / LF_ENUMERATE) de re/pdo/Zone.pdb.
// Nomenclatura 100% idéntica al servidor oficial (incluyendo typos originales como SS_Silience,
// SS_POSIONTIMEADD, SAA_SILIENCE, SAA_RELESEACTION, SAA_TARGETNUMVER, SEIT_STA_SHIELDAC_RATE_INDREASE, etc.).

// SkillEffectType (Zone.pdb enum SkillEffectType, 0..16)
const (
	SE_PHYSICDAMAGE     = 0
	SE_MAGICDAMAGE      = 1
	SE_FIREDAMAGE       = 2
	SE_COLDDAMAGE       = 3
	SE_LIGHTNINGDAMAGE  = 4
	SE_HEALING          = 5
	SE_TELEPORT         = 6
	SE_REVIVAL          = 7
	SE_CURE             = 8
	SE_DISPEL           = 9
	SE_WHOLEHEAL        = 10
	SE_DEFAULT          = 11
	SE_VOLLEY           = 12
	SE_SUMMON           = 13
	SE_METAMORPHOSIS    = 14
	SE_PYRATEDAMAGE     = 15
	MAX_SKILLEFFECTTYPE = 16

	// Extensión post-PDB verificada en data/ActiveSkill.shn (TevaHero_Skill03v01..03, TevaBoss_Skill03v01..03)
	SE_EXT_TEVA_MAXHP_DAMAGE = 16
)

// SkillHitTp (Zone.pdb enum SkillHitTp, 0..6)
const (
	SHT_FROM_PY_NORMAL_HITRATE = 0
	SHT_FROM_MA_NORMAL_HITRATE = 1
	SHT_ALWAYHIT               = 2
	SHT_CURE                   = 3
	SHT_DISPEL                 = 4
	SHT_MANABURN               = 5
	MAX_SKILLHITTP             = 6
)

// SkillSpecial (Zone.pdb enum SkillSpecial, 0..74 + 6 extensiones verificadas en data/ActiveSkill.shn)
const (
	SS_NONE                              = 0
	SS_HEALAMOUNT                        = 1
	SS_CURE                              = 2
	SS_DISPEL                            = 3
	SS_TELEPORT                          = 4
	SS_WHOLEHEALAMOUNT                   = 5
	SS_MANABURN                          = 6
	SS_UNDEADTODMG                       = 7
	SS_DISPELALL                         = 8
	SS_DISPELONE                         = 9
	SS_THHPUP                            = 10
	SS_DIEHPUP                           = 11
	SS_REVIVAL                           = 12
	SS_MAGICFIELD_TICK                   = 13
	SS_MAGICFIELD_KEEP                   = 14
	SS_STEALENCHANT                      = 15
	SS_HPCONVERTSP                       = 16
	SS_HPUPRATE                          = 17
	SS_FLYDURINGCAST                     = 18
	SS_SILVERWING                        = 19
	SS_DISPELDEBUFF                      = 20
	SS_DISPELCURSE                       = 21
	SS_DISPELPOISON                      = 22
	SS_DISPELDISEASE                     = 23
	SS_WHOLEAGGRORATE                    = 24
	SS_WARPING                           = 25
	SS_DISPELRANDOM                      = 26
	SS_DETECT                            = 27
	SS_WHOLEAGGRORANGE                   = 28
	SS_HIDE                              = 29
	SS_Silience                          = 30
	SS_MESMERIZE                         = 31
	SS_SUMMON                            = 32
	SS_METAMORPHOSIS                     = 33
	SS_CROSSCOUNTER                      = 34
	SS_DISPELDEEPER                      = 35
	SS_DASH                              = 36
	SS_DISPELBUFF                        = 37
	SS_DASH2                             = 38
	SS_HPRATE                            = 39
	SS_CURSETIMEADD                      = 40
	SS_FIRETIMEADD                       = 41
	SS_HOLDME                            = 42
	SS_JWALK                             = 43
	SS_POSIONTIMEADD                     = 44
	SS_SHOOTME                           = 45
	SS_DMGCOLLTIMEDOWN                   = 46
	SS_AREATYPE                          = 47
	SS_BOMBDISPELALL                     = 48
	SS_MAGICFIELDPARTY                   = 49
	SS_HEALFRIENDRATE                    = 50
	SS_SETABSTATEFRIEND                  = 51
	SS_RANDOMTARGETNUMBER                = 52
	SS_NEXTTARGETAREA                    = 53
	SS_DMGDOWNRATE                       = 54
	SS_MAXDMGDOWNRATE                    = 55
	SS_SHOTSPEED                         = 56
	SS_TARGETHPDOWNDMGUPRATE             = 57
	SS_JUMP                              = 58
	SS_SETABSTATEME                      = 59
	SS_NOTTARGET                         = 60
	SS_ABKEEPTIME                        = 61
	SS_TOPAGGRONO                        = 62
	SS_RANDOMTARGET                      = 63
	SS_MAGICFIELD_DELAY_START_TIME       = 64
	SS_DISPELABSTATE                     = 65
	SS_BMP_MAGICFIELD_ROTATIONSPEED_RIGHT = 66
	SS_MOVE_CHR                          = 67
	SS_HIDE_CHR_START                    = 68
	SS_HIDE_CHR_END                      = 69
	SS_RECALL                            = 70
	SS_DMGSHARE                          = 71
	SS_SUCKHP                            = 72
	SS_RANDOMTARGETSPOT                  = 73
	MAX_SKILLSPECIAL                     = 74

	// Extensiones post-PDB verificadas en data/ActiveSkill.shn (9.7.7)
	SS_EXT_UTMOST_ARROW    = 74 // UtmostArrow
	SS_EXT_MAGICFIELD_AOE  = 75 // Inferno / FrostNova MagicField
	SS_EXT_KAREN_HEAL_RATE = 76 // BH_KarenHealRate
	SS_EXT_BACKSTAB        = 77 // BackStab
	SS_EXT_SUDDEN_SLASH    = 78 // SuddenSlash
	SS_EXT_TEVA_MAXHP_RATE = 81 // Teva* %MaxHP
)

// SubAbstateAction (Zone.pdb enum SubAbstateAction, 0..121 + 122 SubStaSpellProtect)
const (
	SAA_NONE                = 0
	SAA_STRRATE             = 1
	SAA_STRPLUS             = 2
	SAA_WCPLUS              = 3
	SAA_WCRATE              = 4
	SAA_ACPLUS              = 5
	SAA_ACRATE              = 6
	SAA_DEXPLUS             = 7
	SAA_TBPLUS              = 8
	SAA_TBRATE              = 9
	SAA_THPLUS              = 10
	SAA_THRATE              = 11
	SAA_INTPLUS             = 12
	SAA_MAPLUS              = 13
	SAA_MENTALPLUS          = 14
	SAA_MRPLUS              = 15
	SAA_MRRATE              = 16
	SAA_SHIELDAMOUNT        = 17
	SAA_SHIELDACRATE        = 18
	SAA_NOMOVE              = 19
	SAA_SPEEDRATE           = 20
	SAA_ATTACKSPEEDRATE     = 21
	SAA_MAXHPRATE           = 22
	SAA_MAXSPRATE           = 23
	SAA_DEADHPSPRECOVRATE   = 24
	SAA_NOATTACK            = 25
	SAA_TICK                = 26
	SAA_DOTDAMAGE           = 27
	SAA_CONHEAL             = 28
	SAA_CASTINGTIMEPLUS     = 29
	SAA_HEALAMOUNT          = 30
	SAA_POISONRESISTRATE    = 31
	SAA_DISEASERESISTRATE   = 32
	SAA_CURSERESISTRATE     = 33
	SAA_CRITICALRATE        = 34
	SAA_MAXHPPLUS           = 35
	SAA_MAXSPPLUS           = 36
	SAA_INTRATE             = 37
	SAA_FEAR                = 38
	SAA_ALLSTATEPLUS        = 39
	SAA_REVIVEHEALRATE      = 40
	SAA_COUNT               = 41
	SAA_SILIENCE            = 42
	SAA_DEADLYBLESSING      = 43
	SAA_DAMAGERATE          = 44
	SAA_TARGETENEMY         = 45
	SAA_MARATE              = 46
	SAA_HEALRATE            = 47
	SAA_DOTRATE             = 48
	SAA_AWAY                = 49
	SAA_TOTALDAMAGERATE     = 50
	SAA_DISPELSPEEDRATE     = 51
	SAA_SETABSTATEME        = 52
	SAA_SETABSTATEFRIEND    = 53
	SAA_SETABSTATE          = 54
	SAA_AREA                = 55
	SAA_GTIRESISTRATE       = 56
	SAA_MAXHPRATEDAMAGE     = 57
	SAA_METAABILITY         = 58
	SAA_METASKIN            = 59
	SAA_MISSRATE            = 60
	SAA_REFLECTDAMAGE       = 61
	SAA_RELESEACTION        = 62
	SAA_SCANENEMYUSER       = 63
	SAA_TARGETALL           = 64
	SAA_HIDEENEMY           = 65
	SAA_TARGETNOTME         = 66
	SAA_DOTDIEDAMAGE        = 67
	SAA_ADDALLDOTDMG        = 68
	SAA_ADDBLOODINGDMG      = 69
	SAA_ADDPOISONDMG        = 70
	SAA_EVASIONAMOUNT       = 71
	SAA_USESPRATE           = 72
	SAA_ACMINUS             = 73
	SAA_ACDOWNRATE          = 74
	SAA_SUBTRACTALLDOTDMG   = 75
	SAA_SUBTRACTBLOODINGDMG = 76
	SAA_SUBTRACTPOISONDMG   = 77
	SAA_ATKSPEEDDOWNRATE    = 78
	SAA_AWAYBACK            = 79
	SAA_CRITICALDOWNRATE    = 80
	SAA_DEXMINUS            = 81
	SAA_HEALAMOUNTMINUS     = 82
	SAA_MAMINUS             = 83
	SAA_MADOWNRATE          = 84
	SAA_MAXHPDOWNRATE       = 85
	SAA_MRMINUS             = 86
	SAA_MRDOWNRATE          = 87
	SAA_SPEEDDOWNRATE       = 88
	SAA_STRMINUS            = 89
	SAA_TBMINUS             = 90
	SAA_TBDOWNRATE          = 91
	SAA_THMINUS             = 92
	SAA_THDOWNRATE          = 93
	SAA_WCMINUS             = 94
	SAA_WCDOWNRATE          = 95
	SAA_DOTWCRATE           = 96
	SAA_TARGETNUMVER        = 97
	SAA_DOTMARATE           = 98
	SAA_MENDOWNRATE         = 99
	SAA_USESPDOWN           = 100
	SAA_CRIUPRATE           = 101
	SAA_MRSHIELDRATE        = 102
	SAA_ACSHIELDRATE        = 103
	SAA_MONSTERSTICK        = 104
	SAA_SETACTIVESKILL      = 105
	SAA_HPRATEDAMAGE        = 106
	SAA_EXPRATE             = 107
	SAA_DROPRATE            = 108
	SAA_AWAYBACKSPOT        = 109
	SAA_STOPANI             = 110
	SAA_DOTDMGDOWNRATE      = 111
	SAA_SHIELDRATE          = 112
	SAA_LPAMOUNT            = 113
	SAA_MINHP               = 114
	SAA_DMGDOWNRATE         = 115
	SAA_SPEEDRESISTRATE     = 116
	SAA_MELEE               = 117
	SAA_RANGE               = 118
	SAA_ALLSTATPLUS         = 119
	SAA_RANGEOVER           = 120
	MAX_SUBABSTATEACTION    = 121
	SAA_IGNOREHITS          = 122 // Extensión 9.7.7 (SubStaSpellProtect): ignora N golpes entrantes
)

// DispelAttr (Zone.pdb enum DispelAttr, 0..12)
const (
	DA_NONE        = 0
	DA_GOOD        = 1
	DA_DEBUFF      = 2
	DA_DISEASE     = 3
	DA_POISON      = 4
	DA_CURSE       = 5
	DA_STUN        = 6
	DA_FEAR        = 7
	DA_DEEPER      = 8
	DA_HIDE        = 9
	DA_BOMB        = 10
	DA_CHARGED     = 11
	MAX_DISPELATTR = 12
)

// SubDispelAttr (Zone.pdb enum SubDispelAttr, 0..14)
const (
	SDA_NONE          = 0
	SDA_STUN          = 1
	SDA_MOVESPEED     = 2
	SDA_FEAR          = 3
	SDA_BLOODING      = 4
	SDA_DEEPER        = 5
	SDA_BLIND         = 6
	SDA_REVERSE       = 7
	SDA_BIND          = 8
	SDA_MESMERIZE     = 9
	SDA_SEVERBONE     = 10
	SDA_KNOCKBACK     = 11
	SDA_TBMINUS       = 12
	SDA_GTIRESIST     = 13
	MAX_SUBDISPELATTR = 14
)

// PS_ConditionEnum (Zone.pdb enum PS_ConditionEnum, 0..4)
const (
	PS_CBOWATKRATEKNOCKBACK = 0
	PS_SKILLSPUSEDOWN       = 1
	PS_AREAENEMYSPDOWN      = 2
	PS_MEDMGMISSCRIUPRATE   = 3
	MAX_PS_CONDITIONENUM    = 4
)

// ToggleSkillEnum (Zone.pdb enum ToggleSkillEnum, 0..1)
const (
	TS_HPRATEOFF        = 0
	MAX_TOGGLESKILLENUM = 1
)

// WeaponDemandType (Zone.pdb enum WeaponDemandType, 0..15)
const (
	DT_ONEHAND           = 0
	DT_TWOHAND           = 1
	DT_ALL               = 2
	DT_WEAPON            = 3
	DT_HAMMER            = 4
	DT_MACE              = 5
	DT_NONE              = 6
	DT_SHIELD            = 7
	DT_BOW               = 8
	DT_CBOW              = 9
	DT_STAFF             = 10
	DT_WAND              = 11
	DT_CLAW              = 12
	DT_DSWORD            = 13
	DT_BLADE             = 14
	MAX_WEAPONDEMANDTYPE = 15
)

// SkillEffectIncreaseType (Zone.pdb enum SkillEffectIncreaseType, 0..15)
const (
	SEIT_DAMAGE_RATE_INCREASE                = 0
	SEIT_COOLTIME_RATE_DECREASE              = 1
	SEIT_KEEPTIME_RATE_INCREASE              = 2
	SEIT_USESP_RATE_DECREASE                 = 3
	SEIT_STA_AC_RATE_DECREASE                = 4
	SEIT_AGGRO_RATE_INCREASE                 = 5
	SEIT_STA_DEX_RATE_DECREASE               = 6
	SEIT_SS_RATE_THHPUP                      = 7
	SEIT_STA_MAX_HPSP_RATE_INCREASE          = 8
	SEIT_STA_DEAD_HPSP_RECOVER_RATE_INCREASE = 9
	SEIT_STA_SHIELDAC_RATE_INDREASE          = 10
	SEIT_HEAL_RATE_INCREASE                  = 11
	SEIT_STA_DOT_HEAL_RATE_INCREASE          = 12
	SEIT_STA_WC_RATE_INCEASE                 = 13
	SEIT_STA_SHEILD_BLOCK_RATE_INCREASE      = 14
	MAX_SKILLEFFECTINCREASETYPE              = 15
)

// SubAbstatePriority::StateExchange (Zone.pdb enum SubAbstatePriority::StateExchange, 0..2)
const (
	SAP_NORELATION = 0
	SAP_SUBSCRIPT  = 1
	SAP_VANISH     = 2
)

// AbnormalStateContainer::EnchantFrom (Zone.pdb enum AbnormalStateContainer::EnchantFrom, 0..13)
const (
	EF_DATABASE                  = 0
	EF_PARTYBUFF2MEMBER          = 1
	EF_PARTYBUFF2ME              = 2
	EF_JUSTENCHANTHIDE           = 3
	EF_JUSTENCHANTSWING          = 4
	EF_JUSTENCHANTBATTLEOBJECT   = 5
	EF_JUSTENCHANTSTEALENCHANT   = 6
	EF_JUSTENCHANTIMMORTALPLAYER = 7
	EF_JUSTENCHANTIMMORTALMOB    = 8
	EF_JUSTENCHANTPINESCRIPT     = 9
	EF_JUSTENCHANTIMMORTALREVIVE = 10
	EF_JUSTENCHANTITEMUSE        = 11
	EF_JUSTENCHANTGLOBALACTION   = 12
	EF_SKILLSPECIAL              = 13
)

// AttackType (Zone.pdb enum AttackType, 0..7)
const (
	AT_NORMAL      = 0
	AT_SKILL       = 1
	AT_MAGIC       = 2
	AT_PHYSIC      = 3
	AT_CRITICAL    = 4
	AT_MISS        = 5
	AT_BLOCK       = 6
	MAX_ATTACKTYPE = 7
)

// AbStateSaveTypeEnum (Zone.pdb enum AbStateSaveTypeEnum, 0..4)
const (
	AST_NONE            = 0
	AST_LINK_LOGOFF     = 1
	AST_LINK_LOGOFF_DIE = 2
	AST_LINK_DIE        = 3
	MAX_ABSTATESAVETYPEENUM = 4
)
