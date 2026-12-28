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
	"catatan-keuangan/modules/transactions"
	userprofile "catatan-keuangan/modules/user_profile"
	"catatan-keuangan/modules/users"

	"github.com/gin-gonic/gin"
	"github.com/google/uuid"
)

func InitRoutes(r *gin.Engine) {
	userProfileRepository := userprofile.NewRepository(database.DB)
	userProfileService := userprofile.NewService(userProfileRepository)
	userRepository := users.NewRepository(database.DB)
	userService := users.NewService(userRepository, userProfileService)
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
	assistantExecutor := assistant.NewDBToolExecutor(database.DB, dashboardService, accountRepository)
	assistantLimiter := assistant.NewRateLimiter(config.Cfg.NataAIRateLimitPerMin)
	assistantService := assistant.NewService(assistantClient, assistantExecutor, assistantLimiter, config.Cfg.NataAIMaxTokens)
	assistantHandler := handler.NewAssistantHandler(assistantService)
	sharedMailer := mailer.NewMailAPIMailer()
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
	attachmentService := attachments.NewService(attachmentRepository, "uploads/attachments", "/uploads/attachments")
	transactionService := transactions.NewService(transactionRepository, database.DB, attachmentService, categoryRepository).
		WithNotifier(notificationService)
	transactionHandler := handler.NewTransactionHandler(transactionService).
		WithPeriodLookups(userPeriodLookup, groupPeriodLookup)
	refreshRepository := auth.NewRefreshRepository(database.DB)
	authService := auth.NewService(userRepository, refreshRepository, userProfileService, database.DB).
		WithPendingInvitationNotifier(notificationService)
	authHandler := handler.NewAuthHandler(authService)
	v1 := r.Group("/api/v1")
	{
		v1.POST("/auth/login", authHandler.Login)
		v1.POST("/auth/register", authHandler.Register)
		v1.POST("/auth/verify-email", authHandler.VerifyEmail)
		v1.POST("/auth/resend-verification", authHandler.ResendVerification)
		v1.POST("/auth/refresh", authHandler.RefreshToken)
		v1.POST("/auth/logout", authHandler.Logout)
		v1.POST("/auth/forgot-password", authHandler.ForgotPassword)
		v1.POST("/auth/reset-password", authHandler.ResetPassword)
		v1.GET("/auth/google/login", authHandler.GoogleLogin)
		v1.GET("/auth/google/mobile", authHandler.GoogleLogin)
		v1.POST("/auth/google/mobile", authHandler.GoogleMobileExchange)
		v1.GET("/auth/google/callback", authHandler.GoogleCallback)
		v1.GET("/auth/google/setup", authHandler.GoogleSetupInfo)
		v1.POST("/auth/google/complete", authHandler.GoogleComplete)

		v1.Use(middleware.AuthMiddleware())
		v1.GET("/auth/me", authHandler.Me)
		v1.GET("/dashboard/summary", dashboardHandler.GetSummary)
		v1.POST("/assistant/chat", assistantHandler.Chat)
		v1.GET("/reports/financial", reportHandler.GetFinancialReport)
		v1.GET("/profile", userProfileHandler.GetProfile)
		v1.PUT("/profile", userProfileHandler.UpdateProfile)
		v1.POST("/profile/avatar", userProfileHandler.UploadAvatar)
		v1.DELETE("/profile/avatar", userProfileHandler.DeleteAvatar)
		v1.GET("/users", userHandler.GetAllUsers)
		v1.POST("/users", userHandler.PostUserHandler)
		v1.PUT("/users/password", userHandler.ChangePassword)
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

		v1.POST("/transactions", transactionHandler.CreateTransaction)
		v1.POST("/transactions/transfer", transactionHandler.CreateTransfer)
		v1.GET("/transactions", transactionHandler.GetAllTransactions)
		v1.GET("/transactions/:id", transactionHandler.GetTransactionByID)
		v1.GET("/transactions/account/:account_id", transactionHandler.GetTransactionsByAccountID)
		v1.GET("/transactions/user/:id", transactionHandler.GetTransactionByUserID)
		v1.DELETE("/transactions/:id", transactionHandler.DeleteTransaction)
		v1.PUT("/transactions/:id", transactionHandler.UpdateTransaction)
		v1.GET("/transactions/group/:id", transactionHandler.GetTransactionsByGroupID)

		v1.GET("/notifications", notificationHandler.GetNotificationsHandler)
		v1.GET("/notifications/unread-count", notificationHandler.GetUnreadCountHandler)
		v1.PUT("/notifications/read-all", notificationHandler.MarkAllAsReadHandler)
		v1.PUT("/notifications/:id/read", notificationHandler.MarkAsReadHandler)
		v1.DELETE("/notifications/:id", notificationHandler.DeleteNotificationHandler)
	}
}
