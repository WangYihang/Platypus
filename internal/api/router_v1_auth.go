package api

import (
	"github.com/gin-gonic/gin"
)

// RegisterV1AuthRoutes mounts sign-in and the management of users. info,
// bootstrap, login, passkeys, the exchange of a code and the links are public; refresh answers 410
// for old clients; the rest needs RequireAuth.
func RegisterV1AuthRoutes(engine *gin.Engine, auth *AuthHandler, users *UsersHandler, rbac *RBAC) {
	pub := engine.Group("/api/v1/auth")
	pub.GET("/info", auth.PublicInfo)
	pub.POST("/bootstrap", auth.Bootstrap)
	pub.POST("/login", auth.Login)
	pub.POST("/passkey/options", auth.PasskeySignInOptions)
	pub.POST("/passkey", auth.SignInWithPasskey)
	pub.POST("/cli-codes/exchange", auth.ExchangeCLICode)
	pub.POST("/terminal-codes/exchange", auth.ExchangeTerminalCode)
	pub.POST("/link", auth.LookAtLink)
	pub.POST("/link/account", auth.UseInvitation)
	pub.POST("/link/password", auth.UsePasswordLink)
	pub.POST("/refresh", auth.Refresh) // 410 Gone — kept so old clients learn the deprecation

	authed := engine.Group("/api/v1/auth")
	authed.Use(rbac.RequireAuth())
	engine.POST("/api/v1/auth/logout", ForTerminals, rbac.RequireAuthToSetUp(), auth.Logout)
	authed.PATCH("/password", auth.ChangePassword)
	authed.GET("/sessions", auth.ListSessions)
	authed.DELETE("/sessions/:sid", auth.RevokeSession)

	engine.POST("/api/v1/account/confirm", rbac.RequireAuth(), auth.Confirm)
	engine.POST("/api/v1/account/cli-codes", rbac.RequireAuth(), auth.IssueCLICode)
	engine.POST("/api/v1/account/terminal-codes", rbac.RequireAuth(), auth.IssueTerminalCode)
	account := engine.Group("/api/v1/account/second-factor")
	account.Use(rbac.RequireAuthToSetUp())
	account.GET("", auth.GetSecondFactor)
	account.PUT("", auth.SetSecondFactor)
	account.POST("/new", auth.NewSecondFactor)
	account.POST("/recovery-codes", auth.NewRecoveryCodes)
	account.POST("/remove", auth.TurnOffSecondFactor)

	passkeys := engine.Group("/api/v1/account/passkeys")
	passkeys.Use(rbac.RequireAuth())
	passkeys.GET("", auth.ListPasskeys)
	passkeys.POST("", auth.AddPasskey)
	passkeys.POST("/new", auth.NewPasskey)
	passkeys.POST("/confirm", auth.PasskeyConfirmOptions)
	passkeys.PATCH("/:id", auth.RenamePasskey)
	passkeys.POST("/:id/remove", auth.RemovePasskey)

	RegisterV1UsersRoutes(engine, users, rbac)
}
