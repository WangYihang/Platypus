package alerts

import (
	"github.com/WangYihang/Platypus/internal/secondfactor"
	"github.com/WangYihang/Platypus/internal/storage"
	"github.com/WangYihang/Platypus/internal/translate"
)

// The words of messages about accounts and rights.
var (
	accountEvents  = amount{"%d event about accounts and rights", "%d events about accounts and rights", "%d 个账号和权限事件"}
	accountsWord   = translate.Both("accounts and rights", "账号和权限")
	viewActivity   = translate.Both("View activity", "查看活动")
	todayAt        = translate.Both("today %s", "今天 %s")
	doneBy         = translate.Both("By %s, %s", "由 %s 操作，%s")
	doneByCommand  = translate.Both("By a command on the server, %s", "由服务端上的命令操作，%s")
	commandShort   = translate.Both("by a command on the server", "由服务端上的命令操作")
	takeRoleAway   = translate.Both("If this was not expected, take the role away in Admin → Users.", "如果这不是预期的操作，请在“管理 → 用户”中撤销该角色。")
	takeRoleAwayBy = translate.Both("If this was not expected, take the role away in Admin → Users and make sure that %[1]s is the one using the account of %[1]s.",
		"如果这不是预期的操作，请在“管理 → 用户”中撤销该角色，并确认 %[1]s 的账号是否由本人使用。")
	changeRoleBackBy = translate.Both("If this was not expected, change the role back in Admin → Roles and make sure that %[1]s is the one using the account of %[1]s.",
		"如果这不是预期的操作，请在“管理 → 角色”中改回该角色的权限，并确认 %[1]s 的账号是否由本人使用。")

	nowAdmin    = translate.Both("%s is now an administrator", "%s 成为管理员")
	managesAll  = translate.Both("%s can now manage this server and all hosts.", "%s 现在可以管理此服务端及所有主机。")
	hasRole     = translate.Both("%s now has the role “%s”, which can manage parts of this server.", "%s 现在拥有角色“%s”，可以管理此服务端的部分功能。")
	roleManages = translate.Both("The role “%s” can now manage parts of this server", "角色“%s”现在可以管理此服务端的部分功能")
	roleShort   = translate.Both("the role “%s”", "角色“%s”")
	usersHave   = amount{"%d user", "%d users", "%d 个用户"}
	haveRole    = amount{"%d user has it: %s.", "%d users have it: %s.", "%d 个用户拥有该角色：%s。"}

	factorGone       = translate.Both("The second factor of %s was removed", "%s 的第二步验证已被移除")
	passkeysGone     = translate.Both("The passkeys of %s were removed", "%s 的 passkey 已被移除")
	newPassword      = translate.Both("The password of the administrator %s was changed", "管理员 %s 的密码已被更改")
	passkeysGoneToo  = translate.Both("The passkeys were removed too.", "passkey 也已一并移除。")
	newPasswordShort = translate.Both("password of an administrator changed", "更改管理员密码")
	changedUnasked   = translate.Both("If %[1]s did not ask for this, make sure that %[2]s is the one using the account of %[2]s, and set another password.", "如果 %[1]s 没有提出此请求，请确认 %[2]s 的账号是否由本人使用，并重新设置密码。")
	requirementLess  = map[string]translate.Text{ // by storage.EventAccount.RequiredOf
		secondfactor.RequireNobody:         translate.Both("The server no longer requires a second factor", "服务端不再要求第二步验证"),
		secondfactor.RequireAdministrators: translate.Both("The server now requires a second factor of administrators only", "服务端现在仅要求管理员使用第二步验证"),
	}
	requirementShort = translate.Both("second factor less required", "放宽第二步验证要求")
	mayTurnOff       = translate.Both("Other users can now turn theirs off and sign in with the password alone.", "其他用户现在可以停用第二步验证，仅凭密码登录。")
	allMayTurnOff    = translate.Both("All users can now turn theirs off and sign in with the password alone.", "所有用户现在都可以停用第二步验证，仅凭密码登录。")
	checkRequirement = translate.Both("If this was not expected, change “Require a second factor” back in Admin → Server settings and make sure that %[1]s is the one using the account of %[1]s.",
		"如果这不是预期的操作，请在“管理 → 服务端设置”中改回“要求第二步验证”，并确认 %[1]s 的账号是否由本人使用。")
	passkeysGoneShort = translate.Both("passkeys removed", "移除 passkey")
	passwordAlone     = translate.Both("%s now signs in with the password alone.", "%s 现在仅凭密码即可登录。")
	resetUnlessAsked  = translate.Both("If %[1]s did not ask for this, reset the password of %[1]s.", "如果 %[1]s 没有提出此请求，请重置 %[1]s 的密码。")

	tokenMade    = translate.Both("%s created an access token with wide rights", "%s 创建了权限较大的访问令牌")
	tokenWidened = translate.Both("%s gave an access token wide rights", "%s 为访问令牌授予了较大的权限")
	tokenSecret  = translate.Both("%s gave an access token with wide rights a new secret", "%s 更换了权限较大的访问令牌的密钥")
	tokenUntil   = translate.Both("Token “%s”, valid until %s", "令牌“%s”，有效期至 %s")
	tokenOf      = translate.Both("“%s” of %s", "%[2]s 的“%[1]s”")
	tokenCan     = map[string]translate.Text{ // by storage.EventAccount.Can
		storage.CanManage: translate.Both("It can manage this server.", "该令牌可管理此服务端。"),
		storage.CanExec:   translate.Both("It can run commands on the hosts of all projects.", "该令牌可在所有项目的主机上执行命令。"),
		storage.CanChange: translate.Both("It can change the hosts of all projects or control them.", "该令牌可更改或控制所有项目的主机。"),
		storage.CanSecret: translate.Both("It can read files or secrets of all projects, or enroll hosts in them.", "该令牌可读取所有项目的文件或敏感信息，或在其中注册主机。"),
	}
	tokenCanIn = map[string]translate.Text{ // of several projects, not all
		storage.CanExec:   translate.Both("It can run commands on the hosts of %d projects.", "该令牌可在 %d 个项目的主机上执行命令。"),
		storage.CanChange: translate.Both("It can change the hosts of %d projects or control them.", "该令牌可更改或控制 %d 个项目的主机。"),
		storage.CanSecret: translate.Both("It can read files or secrets of %d projects, or enroll hosts in them.", "该令牌可读取 %d 个项目的文件或敏感信息，或在其中注册主机。"),
	}

	resetUnlessThem = translate.Both("If this was not %[1]s, reset the password of %[1]s. That also revokes the sessions and tokens of %[1]s.",
		"如果这不是 %[1]s 本人的操作，请重置 %[1]s 的密码。该操作会同时吊销其会话和令牌。")

	newNetworkOf = translate.Both("%s signed in from a new network", "%s 从新的网络登录")
	notSeenFor   = amount{"%[2]s is an administrator and has not signed in from this network in the last day.",
		"%[2]s is an administrator and has not signed in from this network in the last %[1]d days.", "%[2]s 是管理员，过去 %[1]d 天内未从此网络登录。"}
	signedInBy   = translate.Both("Signed in with: %s.", "登录方式：%s。")
	signedInWith = map[string]translate.Text{ // by storage.EventAccount.Method
		"password":                   translate.Both("password", "密码"),
		"password_and_code":          translate.Both("password and code", "密码和验证码"),
		"password_and_recovery_code": translate.Both("password and recovery code", "密码和恢复码"),
		"passkey":                    translate.Both("passkey", "passkey"),
		"command_line_code":          translate.Both("a code for the command line", "用于命令行的登录码"),
	}

	manyFailed         = translate.Both("%d failed sign-ins in a row for %s", "%[2]s 的账号连续 %[1]d 次登录失败")
	failedShort        = translate.Both("%d in a row", "连续 %d 次")
	lastFrom           = translate.Both("The last from %s", "最近一次来自 %s")
	lastAt             = translate.Both("The last %s", "最近一次：%s")
	wrongPasswords     = translate.Both("The password was wrong. The server now limits how often a password can be tried for this account.", "密码不正确。服务端已限制此账号的密码登录频率。")
	protectAccount     = translate.Both("If %s has not forgotten the password, somebody may be guessing it. A second factor or a passkey protects the account.", "如果 %[1]s 没有忘记密码，则可能有人在猜测密码。建议 %[1]s 启用第二步验证或 passkey。")
	passwordKnown      = translate.Both("Somebody may know the password of %s", "%s 的密码可能已泄露")
	rightPasswordShort = translate.Both("right password, wrong codes", "密码正确，验证码错误")
	wrongCodes         = translate.Both("The password was right, but %d codes in a row were wrong.", "有人输入了正确的密码，但连续 %d 次输入了错误的验证码。")
	noCodes            = translate.Both("The password was right in %d sign-ins in a row, but nobody entered a code or used a passkey.", "连续 %d 次登录输入了正确的密码，但没有输入验证码或使用 passkey。")
	noCodeShort        = translate.Both("right password, no code", "密码正确，未输入验证码")
	askThem            = translate.Both("Ask %[1]s. If it was somebody else, reset the password of %[1]s.", "请联系 %[1]s 确认。如果不是本人的操作，请重置 %[1]s 的密码。")
	noMoreToday        = translate.Both("There are no more messages about failed sign-ins today; see the activity log.", "今天不再发送此类登录失败的消息，后续记录请查看活动。")

	messagesOffBy = map[string]translate.Text{ // by storage.EventAccount.Change
		storage.ChannelDeleted:    translate.Both("%s deleted the channel “%s”", "%s 删除了渠道“%s”"),
		storage.ChannelTurnedOff:  translate.Both("%s turned off the channel “%s”", "%s 停用了渠道“%s”"),
		storage.ChannelTellsLess:  translate.Both("%s turned off messages about accounts and rights in the channel “%s”", "%s 在渠道“%s”中关闭了账号和权限消息"),
		storage.ChannelNewAddress: translate.Both("%s changed the address or key of the channel “%s”", "%s 更改了渠道“%s”的地址或密钥"),
	}
	messagesOffShort = translate.Both("channel changed", "渠道变更")
	lastMessage      = translate.Both("This is the last message of this channel.", "这是此渠道的最后一条消息。")
	lastMessageHere  = translate.Both("This is the last message here. The next ones go to the new address.", "这是此处的最后一条消息，之后的消息将发送到新的地址。")
	noLongerTold     = translate.Both("No longer told: %s.", "不再通知：%s。")
	checkChannels    = translate.Both("If this was not expected, check Admin → Server channels and make sure that %[1]s is the one using the account of %[1]s.",
		"如果这不是预期的操作，请检查“管理 → 服务端渠道”，并确认 %[1]s 的账号是否由本人使用。")
)
