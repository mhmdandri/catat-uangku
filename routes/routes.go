package routes

import (
	"catatan-keuangan/config"
	"catatan-keuangan/database"
	"catatan-keuangan/handler"
	"catatan-keuangan/middleware"
	"catatan-keuangan/modules/accounts"
	"catatan-keuangan/modules/assistant"
	"catatan-keuangan/modules/attachments"
	"catatan-keuangan/modules/auth"
	"catatan-keuangan/modules/categories"
	"catatan-keuangan/modules/common"
	"catatan-keuangan/modules/dashboard"
	"catatan-keuangan/modules/groups"
	"catatan-keuangan/modules/invitations"
	"catatan-keuangan/modules/mailer"
	"catatan-keuangan/modules/notifications"
	"catatan-keuangan/modules/reports"
	splitbills "catatan-keuangan/modules/split_bills"
	"catatan-keuangan/modules/transactions"
	userprofile "catatan-keuangan/modules/user_profile"
	"catatan-keuangan/modules/users"

	"github.com/gin-gonic/gin"
	"github.com/google/uuid"
	"time"
)

func InitRoutes(r *gin.Engine) {
	sharedMailer := mailer.NewMailAPIMailer()
	refreshRepository := auth.NewRefreshRepository(database.DB)
	emailChangeRepository := users.NewEmailChangeRepository(database.DB)
	userProfileRepository := userprofile.NewRepository(database.DB)
	userProfileService := userprofile.NewService(userProfileRepository)
	userRepository := users.NewRepository(database.DB)
	userService := users.NewService(userRepository, userProfileService).
		WithSessionRevoker(refreshRepository).
		WithEmailChange(emailChangeRepository, sharedMailer)
	userHandler := handler.NewUserHandler(userService)
	userProfileHandler := handler.NewUserProfileHandler(userProfileService)
	accountRepository := accounts.NewRepository(database.DB)
	accountService := accounts.NewService(accountRepository, database.DB)
	accountHandler := handler.NewAccountHandler(accountService)
	userPeriodLookup := func(userID uuid.UUID) int {
		profile, err := userProfileRepository.GetProfileByUserID(userID)
		if err != nil {
			return 1
		}
		return common.NormalizePeriodStartDay(profile.PeriodStartDay)
	}

	dashboardRepository := dashboard.NewRepository(database.DB)
	dashboardService := dashboard.NewService(dashboardRepository, accountRepository).
		WithUserPeriodLookup(userPeriodLookup)
	dashboardHandler := handler.NewDashboardHandler(dashboardService)

	assistantClient := assistant.NewOpenAICompatClient(
		config.Cfg.NataAIBaseURL,
		config.Cfg.NataAIAPIKey,
		config.Cfg.NataAIModel,
		config.Cfg.NataAIMaxTokens,
	)
	assistantExecutor := assistant.NewDBToolExecutor(database.DB, dashboardService, accountRepository).
		WithUserPeriodLookup(userPeriodLookup)
	assistantLimiter := assistant.NewRateLimiter(config.Cfg.NataAIRateLimitPerMin)
	assistantService := assistant.NewService(assistantClient, assistantExecutor, assistantLimiter, config.Cfg.NataAIMaxTokens)
	assistantHandler := handler.NewAssistantHandler(assistantService)
	notificationRepository := notifications.NewRepository(database.DB)
	notificationService := notifications.NewService(notificationRepository)
	notificationHandler := handler.NewNotificationHandler(notificationService)

	groupRepository := groups.NewRepository(database.DB)
	groupPeriodLookup := func(groupID uuid.UUID) int {
		var periodStartDay int
		if err := database.DB.Table("groups").
			Select("period_start_day").
			Where("id = ?", groupID).
			Scan(&periodStartDay).Error; err != nil {
			return 1
		}
		return common.NormalizePeriodStartDay(periodStartDay)
	}
	groupService := groups.NewService(groupRepository, database.DB).WithNotifier(notificationService)
	groupHandler := handler.NewGroupHandler(groupService)
	reportRepository := reports.NewRepository(database.DB)
	reportService := reports.NewService(reportRepository, groupRepository).
		WithUserPeriodLookup(userPeriodLookup)
	reportHandler := handler.NewReportHandler(reportService)
	invitationRepository := invitations.NewRepository(database.DB)
	invitationService := invitations.NewService(invitationRepository, database.DB).
		WithMailer(sharedMailer).
		WithNotifier(notificationService)
	invitationHandler := handler.NewInvitationHandler(invitationService)
	categoryRepository := categories.NewRepository(database.DB)
	categoryService := categories.NewService(categoryRepository, database.DB)
	categoryHandler := handler.NewCategory(categoryService)
	transactionRepository := transactions.NewRepository(database.DB)
	attachmentRepository := attachments.NewRepository(database.DB)
	attachmentService := attachments.NewService(attachmentRepository, "uploads/attachments", "/api/v1/attachments")
	transactionService := transactions.NewService(transactionRepository, database.DB, attachmentService, categoryRepository).
		WithNotifier(notificationService)
	transactionHandler := handler.NewTransactionHandler(transactionService).
		WithPeriodLookups(userPeriodLookup, groupPeriodLookup)
	attachmentHandler := handler.NewAttachmentHandler(attachmentService, transactionService)
	splitBillService := splitbills.NewService(database.DB, transactionService)
	splitBillHandler := handler.NewSplitBillHandler(splitBillService).WithAIClient(assistantClient)
	authService := auth.NewService(userRepository, refreshRepository, userProfileService, database.DB).
		WithPendingInvitationNotifier(notificationService)
	authHandler := handler.NewAuthHandler(authService)
	// Rate limiters (M04): in-memory bounded token bucket tanpa Redis tambahan.
	loginIPLimiter := middleware.NewRateLimiter(middleware.RateLimitConfig{
		Requests: 10, Burst: 15, Window: time.Minute, KeyFunc: middleware.IPKey,
	})
	loginAccountLimiter := middleware.NewRateLimiter(middleware.RateLimitConfig{
		Requests: 5, Window: 15 * time.Minute, KeyFunc: middleware.CompositeIPAndEmailKey,
	})
	registerIPLimiter := middleware.NewRateLimiter(middleware.RateLimitConfig{
		Requests: 5, Window: 15 * time.Minute, KeyFunc: middleware.IPKey,
	})
	forgotIPLimiter := middleware.NewRateLimiter(middleware.RateLimitConfig{
		Requests: 5, Window: 15 * time.Minute, KeyFunc: middleware.IPKey,
	})
	forgotEmailLimiter := middleware.NewRateLimiter(middleware.RateLimitConfig{
		Requests: 3, Window: 15 * time.Minute, KeyFunc: middleware.EmailHashKey,
	})
	resetIPLimiter := middleware.NewRateLimiter(middleware.RateLimitConfig{
		Requests: 10, Window: 15 * time.Minute, KeyFunc: middleware.IPKey,
	})
	resendIPLimiter := middleware.NewRateLimiter(middleware.RateLimitConfig{
		Requests: 5, Window: 15 * time.Minute, KeyFunc: middleware.IPKey,
	})
	resendEmailLimiter := middleware.NewRateLimiter(middleware.RateLimitConfig{
		Requests: 3, Window: 15 * time.Minute, KeyFunc: middleware.EmailHashKey,
	})
	refreshIPLimiter := middleware.NewRateLimiter(middleware.RateLimitConfig{
		Requests: 30, Window: time.Minute, KeyFunc: middleware.IPKey,
	})
	uploadIPLimiter := middleware.NewRateLimiter(middleware.RateLimitConfig{
		Requests: 20, Window: time.Minute, KeyFunc: middleware.IPKey,
	})
	uploadUserLimiter := middleware.NewRateLimiter(middleware.RateLimitConfig{
		Requests: 15, Window: time.Minute, KeyFunc: middleware.UserIDKey,
	})

	r.GET("/healthz", func(c *gin.Context) {
		c.JSON(200, gin.H{"status": "ok"})
	})
	v1 := r.Group("/api/v1")
	{
		v1.POST("/auth/login", loginIPLimiter.Middleware(), loginAccountLimiter.Middleware(), authHandler.Login)
		v1.POST("/auth/register", registerIPLimiter.Middleware(), authHandler.Register)
		v1.POST("/auth/verify-email", resetIPLimiter.Middleware(), authHandler.VerifyEmail)
		v1.POST("/auth/resend-verification", resendIPLimiter.Middleware(), resendEmailLimiter.Middleware(), authHandler.ResendVerification)
		v1.POST("/auth/refresh", refreshIPLimiter.Middleware(), authHandler.RefreshToken)
		v1.POST("/auth/logout", authHandler.Logout)
		v1.POST("/auth/forgot-password", forgotIPLimiter.Middleware(), forgotEmailLimiter.Middleware(), authHandler.ForgotPassword)
		v1.POST("/auth/reset-password", resetIPLimiter.Middleware(), authHandler.ResetPassword)
		v1.POST("/users/email/confirm", resetIPLimiter.Middleware(), userHandler.ConfirmEmailChange)
		v1.GET("/auth/google/login", authHandler.GoogleLogin)
		v1.GET("/auth/google/mobile", authHandler.GoogleLogin)
		v1.POST("/auth/google/mobile", authHandler.GoogleMobileExchange)
		v1.GET("/auth/google/callback", authHandler.GoogleCallback)
		v1.GET("/auth/google/setup", authHandler.GoogleSetupInfo)
		v1.POST("/auth/google/complete", authHandler.GoogleComplete)
		v1.GET("/public/split-bills/pay/:token", splitBillHandler.GetPublicShare)
		v1.POST("/public/split-bills/pay/:token/confirm", splitBillHandler.ConfirmPublicPayment)

		v1.Use(middleware.AuthMiddleware())
		v1.GET("/auth/me", authHandler.Me)
		v1.GET("/dashboard/summary", dashboardHandler.GetSummary)
		v1.POST("/assistant/chat", assistantHandler.Chat)
		v1.GET("/assistant/suggestions", assistantHandler.Suggestions)
		v1.GET("/reports/financial", reportHandler.GetFinancialReport)
		v1.GET("/profile", userProfileHandler.GetProfile)
		v1.PUT("/profile", userProfileHandler.UpdateProfile)
		v1.POST("/profile/avatar", uploadIPLimiter.Middleware(), uploadUserLimiter.Middleware(), userProfileHandler.UploadAvatar)
		v1.DELETE("/profile/avatar", userProfileHandler.DeleteAvatar)
		v1.GET("/users", userHandler.GetAllUsers)
		v1.POST("/users", userHandler.PostUserHandler)
		v1.PUT("/users/password", userHandler.ChangePassword)
		v1.POST("/users/email/request-change", userHandler.RequestEmailChange)
		v1.GET("/users/:id", userHandler.GetUserByID)
		v1.PUT("/users/:id", userHandler.UpdateUserHandler)
		v1.DELETE("/users/:id", userHandler.DeleteUserHandler)

		v1.POST("/accounts", accountHandler.CreateAccountHandler)
		v1.GET("/accounts/:id", accountHandler.GetAccountByIDHandler)
		v1.PUT("/accounts/:id", accountHandler.UpdateAccountHandler)
		v1.DELETE("/accounts/:id", accountHandler.DeleteAccountHandler)
		v1.GET("/accounts/user/:id", accountHandler.GetAccountByUserIDHandler)

		v1.POST("/groups", groupHandler.CreateGroupHandler)
		v1.GET("/groups/:id", groupHandler.GetGroupByIDHandler)
		v1.PUT("/groups/:id", groupHandler.UpdateGroupHandler)
		v1.DELETE("/groups/:id", groupHandler.DeleteGroupHandler)
		v1.DELETE("/groups/:id/members/:member_id", groupHandler.RemoveGroupMemberHandler)
		v1.GET("/groups/user/:id", groupHandler.GetGroupByUserID)

		v1.POST("/invitations", invitationHandler.SendInvitationGroupHandler)
		v1.GET("/invitations/pending", invitationHandler.GetPendingInvitationsForUserHandler)
		v1.GET("/invitations/preview", invitationHandler.PreviewInvitationHandler)
		v1.GET("/invitations/group/:id", invitationHandler.GetPendingInvitationsByGroupHandler)
		v1.POST("/invitations/accept", invitationHandler.AcceptInvitationGroupHandler)
		v1.POST("/invitations/decline", invitationHandler.DeclineInvitationGroupHandler)
		v1.DELETE("/invitations/:id", invitationHandler.RevokeInvitationHandler)

		v1.POST("/categories", categoryHandler.CreateCategoryHandler)
		v1.GET("/categories", categoryHandler.GetAllCategoriesHandler)
		v1.DELETE("/categories/:id", categoryHandler.DeleteCategoryHandler)

		v1.POST("/transactions", uploadIPLimiter.Middleware(), uploadUserLimiter.Middleware(), transactionHandler.CreateTransaction)
		v1.POST("/transactions/transfer", transactionHandler.CreateTransfer)
		v1.GET("/transactions/transfer/:id", transactionHandler.GetTransfer)
		v1.PUT("/transactions/transfer/:id", transactionHandler.UpdateTransfer)
		v1.GET("/transactions", transactionHandler.GetAllTransactions)
		v1.GET("/transactions/:id", transactionHandler.GetTransactionByID)
		v1.GET("/transactions/account/:account_id", transactionHandler.GetTransactionsByAccountID)
		v1.GET("/transactions/user/:id", transactionHandler.GetTransactionByUserID)
		v1.DELETE("/transactions/:id", transactionHandler.DeleteTransaction)
		v1.PUT("/transactions/:id", uploadIPLimiter.Middleware(), uploadUserLimiter.Middleware(), transactionHandler.UpdateTransaction)
		v1.GET("/transactions/group/:id", transactionHandler.GetTransactionsByGroupID)

		v1.GET("/attachments/:id", attachmentHandler.GetAttachment)
		v1.DELETE("/attachments/:id", attachmentHandler.DeleteAttachment)

		v1.GET("/notifications", notificationHandler.GetNotificationsHandler)
		v1.GET("/notifications/unread-count", notificationHandler.GetUnreadCountHandler)
		v1.PUT("/notifications/read-all", notificationHandler.MarkAllAsReadHandler)
		v1.PUT("/notifications/:id/read", notificationHandler.MarkAsReadHandler)
		v1.DELETE("/notifications/:id", notificationHandler.DeleteNotificationHandler)

		v1.POST("/split-bills", splitBillHandler.Create)
		v1.POST("/split-bills/parse-receipt", splitBillHandler.ParseReceipt)
		v1.GET("/split-bills", splitBillHandler.List)
		v1.GET("/split-bills/summary", splitBillHandler.Summary)
		v1.GET("/split-bills/:id", splitBillHandler.GetByID)
		v1.PUT("/split-bills/shares/:share_id/settle", splitBillHandler.SettleShare)
		v1.POST("/split-bills/shares/:share_id/link", splitBillHandler.GetSharePaymentLink)
		v1.DELETE("/split-bills/:id", splitBillHandler.Delete)
	}
}
