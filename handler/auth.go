package handler

import (
	"catatan-keuangan/config"
	"catatan-keuangan/modules/auth"
	"catatan-keuangan/modules/users"
	"errors"
	"log"
	"net/http"
	"net/url"
	"strconv"
	"time"

	"github.com/gin-gonic/gin"
	"github.com/google/uuid"
)

type authHandler struct {
	authService auth.Service
	turnstile   *auth.TurnstileVerifier
}

func NewAuthHandler(authService auth.Service) *authHandler {
	return &authHandler{authService: authService, turnstile: auth.NewTurnstileVerifierFromEnv()}
}

type registerBody struct {
	users.UserRequest
	TurnstileToken string `json:"turnstile_token"`
}

type loginBody struct {
	auth.LoginRequest
	TurnstileToken string `json:"turnstile_token"`
}

// GoogleLogin godoc
// @Summary Dapatkan URL login Google
// @Description Mengembalikan URL Google OAuth dan menyimpan state/remember di cookie.
// @Tags Auth
// @Produce json
// @Param remember query bool false "Set true untuk sesi lebih lama"
// @Success 200 {object} URLResponse
// @Failure 400 {object} ErrorResponse
// @Router /auth/google/login [get]
func (h *authHandler) GoogleLogin(c *gin.Context) {
	remember := c.Query("remember") == "true"
	state := uuid.NewString()
	if c.FullPath() == "/api/v1/auth/google/mobile" {
		challenge := c.Query("challenge")
		if !validMobileChallenge(challenge) {
			c.JSON(400, gin.H{"error": "challenge tidak valid"})
			return
		}
		state = "mobile." + challenge + "." + state
	}
	loginURL, err := h.authService.GoogleLoginURL(state)
	if err != nil {
		c.JSON(http.StatusServiceUnavailable, gin.H{"error": err.Error()})
		return
	}

	maxAge := int((10 * time.Minute) / time.Second)
	sameSite := oauthCookieSameSite()
	setAuthCookieWithSameSite(c, "oauth_state", state, maxAge, sameSite)
	setAuthCookieWithSameSite(c, "oauth_remember", strconv.FormatBool(remember), maxAge, sameSite)

	if mobileChallenge(state) != "" {
		c.Redirect(http.StatusFound, loginURL)
		return
	}
	c.JSON(http.StatusOK, gin.H{"url": loginURL})
}

// GoogleCallback godoc
// @Summary Callback Google OAuth
// @Description Tukar code Google menjadi access/refresh token atau sesi setup akun pertama kali.
// @Tags Auth
// @Produce json
// @Success 200 {object} AccessTokenResponse
// @Failure 400 {object} ErrorResponse
// @Router /auth/google/callback [get]
func (h *authHandler) GoogleCallback(c *gin.Context) {
	clearOAuthTempCookies := func() {
		sameSite := oauthCookieSameSite()
		setAuthCookieWithSameSite(c, "oauth_state", "", -1, sameSite)
		setAuthCookieWithSameSite(c, "oauth_remember", "", -1, sameSite)
	}

	frontendRedirect := ""
	if config.Cfg != nil {
		frontendRedirect = config.Cfg.FrontendRedirectURL
	}

	redirectWithError := func(msg string) {
		clearOAuthTempCookies()

		if frontendRedirect != "" {
			if target, err := url.Parse(frontendRedirect); err == nil {
				q := target.Query()
				q.Set("error", msg)
				target.RawQuery = q.Encode()
				c.Redirect(http.StatusTemporaryRedirect, target.String())
				return
			}
		}
		c.JSON(http.StatusBadRequest, gin.H{"error": msg})
	}

	rememberCookie, _ := c.Cookie("oauth_remember")
	remember := rememberCookie == "true"

	stateCookie, err := c.Cookie("oauth_state")
	stateQuery := c.Query("state")
	if err != nil || stateCookie == "" || stateCookie != stateQuery {
		redirectWithError("state tidak valid")
		return
	}

	if challenge := mobileChallenge(stateQuery); challenge != "" {
		clearOAuthTempCookies()
		if c.Query("error") != "" || c.Query("code") == "" {
			c.Redirect(http.StatusFound, mobileReturn+"?error=cancelled")
			return
		}
		ticket := saveMobileGrant(challenge, c.Query("code"), remember)
		c.Redirect(http.StatusFound, mobileReturn+"?ticket="+ticket)
		return
	}
	if oauthErr := c.Query("error"); oauthErr != "" {
		redirectWithError("login Google dibatalkan")
		return
	}

	code := c.Query("code")
	if code == "" {
		redirectWithError("code kosong")
		return
	}

	result, err := h.authService.GoogleCallback(c.Request.Context(), code, remember)
	if err != nil {
		redirectWithError(err.Error())
		return
	}

	clearOAuthTempCookies()
	finishGoogle(c, result, remember, frontendRedirect)
}
func finishGoogle(c *gin.Context, result auth.GoogleCallbackResult, remember bool, frontendRedirect string) {
	sameSite := oauthCookieSameSite()
	if result.NeedsSetup {
		setAuthCookie(c, "access_token", "", -1)
		setAuthCookie(c, "refresh_token", "", -1)
		setAuthCookieWithSameSite(c, "oauth_setup_token", result.SetupToken, 30*60, sameSite)

		if frontendRedirect != "" {
			if target, err := url.Parse(frontendRedirect); err == nil {
				q := target.Query()
				q.Set("mode", "setup")
				target.RawQuery = q.Encode()
				c.Redirect(http.StatusTemporaryRedirect, target.String())
				return
			}
		}

		c.JSON(http.StatusOK, gin.H{"needs_setup": true})
		return
	}

	lifespan := 4 * time.Hour
	if remember {
		lifespan = 7 * 24 * time.Hour
	}
	maxAge := int(lifespan / time.Second)
	setAuthCookieWithSameSite(c, "oauth_setup_token", "", -1, sameSite)
	setAuthCookie(c, "access_token", result.AccessToken, 15*60)
	setAuthCookie(c, "refresh_token", result.RefreshToken, maxAge)

	if frontendRedirect != "" {
		if target, err := url.Parse(frontendRedirect); err == nil {
			c.Redirect(http.StatusTemporaryRedirect, target.String())
			return
		}
	}

	c.JSON(http.StatusOK, gin.H{"access_token": result.AccessToken})
}

// GoogleSetupInfo godoc
// @Summary Ambil data awal pendaftaran Google OAuth
// @Tags Auth
// @Produce json
// @Success 200 {object} auth.GoogleSetupInfoResponse
// @Failure 401 {object} ErrorResponse
// @Failure 409 {object} ErrorResponse
// @Router /auth/google/setup [get]
func (h *authHandler) GoogleSetupInfo(c *gin.Context) {
	setupToken, err := c.Cookie("oauth_setup_token")
	if err != nil || setupToken == "" {
		c.JSON(http.StatusUnauthorized, gin.H{"error": auth.ErrInvalidGoogleSetupToken.Error()})
		return
	}
	if decoded, decErr := url.QueryUnescape(setupToken); decErr == nil {
		setupToken = decoded
	}

	info, err := h.authService.GetGoogleSetupInfo(setupToken)
	if err != nil {
		setAuthCookieWithSameSite(c, "oauth_setup_token", "", -1, oauthCookieSameSite())
		status := http.StatusUnauthorized
		if errors.Is(err, auth.ErrOAuthEmailAlreadyRegistered) {
			status = http.StatusConflict
		}
		c.JSON(status, gin.H{"error": err.Error()})
		return
	}

	c.JSON(http.StatusOK, info)
}

// GoogleComplete godoc
// @Summary Selesaikan pendaftaran user pertama kali via Google OAuth
// @Tags Auth
// @Accept json
// @Produce json
// @Param request body auth.GoogleCompleteRequest true "Username dan password baru"
// @Success 200 {object} AccessTokenResponse
// @Failure 400 {object} ErrorResponse
// @Failure 401 {object} ErrorResponse
// @Failure 409 {object} ErrorResponse
// @Router /auth/google/complete [post]
func (h *authHandler) GoogleComplete(c *gin.Context) {
	setupToken, err := c.Cookie("oauth_setup_token")
	if err != nil || setupToken == "" {
		c.JSON(http.StatusUnauthorized, gin.H{"error": auth.ErrInvalidGoogleSetupToken.Error()})
		return
	}
	if decoded, decErr := url.QueryUnescape(setupToken); decErr == nil {
		setupToken = decoded
	}

	var req auth.GoogleCompleteRequest
	if err := c.ShouldBindJSON(&req); err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"error": "input tidak valid"})
		return
	}

	access, refresh, remember, _, err := h.authService.CompleteGoogleSetup(setupToken, req)
	if err != nil {
		if errors.Is(err, auth.ErrInvalidGoogleSetupToken) {
			setAuthCookieWithSameSite(c, "oauth_setup_token", "", -1, oauthCookieSameSite())
			c.JSON(http.StatusUnauthorized, gin.H{"error": err.Error()})
			return
		}
		if errors.Is(err, auth.ErrOAuthEmailAlreadyRegistered) {
			setAuthCookieWithSameSite(c, "oauth_setup_token", "", -1, oauthCookieSameSite())
			c.JSON(http.StatusConflict, gin.H{"error": err.Error()})
			return
		}
		c.JSON(http.StatusBadRequest, gin.H{"error": err.Error()})
		return
	}

	lifespan := 4 * time.Hour
	if remember {
		lifespan = 7 * 24 * time.Hour
	}
	maxAge := int(lifespan / time.Second)
	setAuthCookieWithSameSite(c, "oauth_setup_token", "", -1, oauthCookieSameSite())
	setAuthCookie(c, "access_token", access, 15*60)
	setAuthCookie(c, "refresh_token", refresh, maxAge)

	c.JSON(http.StatusOK, gin.H{"access_token": access})
}

// Register godoc
// @Summary Daftar user baru
// @Tags Auth
// @Accept json
// @Produce json
// @Param request body users.UserRequest true "Data registrasi"
// @Success 201 {object} UserDataResponse
// @Failure 400 {object} ErrorResponse
// @Router /auth/register [post]
func (h *authHandler) Register(c *gin.Context) {
	var body registerBody
	if err := c.ShouldBindJSON(&body); err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"error": "input tidak valid"})
		return
	}

	if err := h.turnstile.Verify(c.Request.Context(), body.TurnstileToken, c.ClientIP(), auth.TurnstileActionSignup); err != nil {
		c.JSON(http.StatusForbidden, gin.H{"error": err.Error()})
		return
	}

	user, err := h.authService.Register(c.Request.Context(), body.UserRequest)
	if err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"error": err.Error()})
		return
	}

	c.JSON(http.StatusCreated, gin.H{
		"data":                  users.FormatUserResponse(user),
		"requires_verification": user.EmailVerifiedAt == nil,
		"message":               "Registrasi berhasil. Silakan cek email Anda untuk verifikasi akun.",
	})
}

// Login godoc
// @Summary Login user
// @Tags Auth
// @Accept json
// @Produce json
// @Param request body auth.LoginRequest true "Data login"
// @Success 200 {object} AccessTokenResponse
// @Failure 400 {object} ErrorResponse
// @Router /auth/login [post]
func (h *authHandler) Login(c *gin.Context) {
	var body loginBody
	if err := c.ShouldBindJSON(&body); err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"error": "input tidak valid"})
		return
	}

	if err := h.turnstile.Verify(c.Request.Context(), body.TurnstileToken, c.ClientIP(), auth.TurnstileActionLogin); err != nil {
		c.JSON(http.StatusForbidden, gin.H{"error": err.Error()})
		return
	}

	lifespan := 4 * time.Hour
	if body.RememberMe {
		lifespan = 7 * 24 * time.Hour
	}

	access, refresh, _, err := h.authService.Login(body.LoginRequest)
	if err != nil {
		if errors.Is(err, auth.ErrEmailNotVerified) {
			c.JSON(http.StatusForbidden, gin.H{
				"error": err.Error(),
				"code":  "EMAIL_NOT_VERIFIED",
			})
			return
		}
		c.JSON(http.StatusBadRequest, gin.H{"error": err.Error()})
		return
	}

	maxAge := int(lifespan / time.Second)
	setAuthCookie(c, "refresh_token", refresh, maxAge)

	c.JSON(http.StatusOK, gin.H{"access_token": access})
}

// RefreshToken godoc
// @Summary Refresh access token
// @Description Menggunakan cookie refresh_token untuk mendapatkan access token baru.
// @Tags Auth
// @Produce json
// @Success 200 {object} AccessTokenResponse
// @Failure 401 {object} ErrorResponse
// @Router /auth/refresh [post]
func (h *authHandler) RefreshToken(c *gin.Context) {
	rt, err := c.Cookie("refresh_token")
	if err != nil {
		c.JSON(http.StatusUnauthorized, gin.H{"error": "refresh token tidak ada"})
		return
	}
	decoded, decodeErr := url.QueryUnescape(rt)
	if decodeErr == nil {
		rt = decoded
	}
	access, newRefresh, expiresAt, _, err := h.authService.Refresh(rt)
	if err != nil {
		setAuthCookie(c, "access_token", "", -1)
		setAuthCookie(c, "refresh_token", "", -1)
		c.JSON(http.StatusUnauthorized, gin.H{"error": "sesi berakhir, silakan masuk kembali"})
		return
	}

	remaining := int(time.Until(expiresAt).Seconds())
	if remaining < 1 {
		remaining = 1
	}
	setAuthCookie(c, "refresh_token", newRefresh, remaining)

	c.JSON(http.StatusOK, gin.H{"access_token": access})
}

// Me godoc
// @Summary Profil user dari token
// @Tags Auth
// @Security BearerAuth
// @Produce json
// @Success 200 {object} AuthMeResponse
// @Failure 401 {object} ErrorResponse
// @Router /auth/me [get]
func (h *authHandler) Me(c *gin.Context) {
	userIDVal, ok := c.Get("userID")
	if !ok {
		c.JSON(http.StatusUnauthorized, gin.H{"error": "userID tidak ditemukan di token"})
		return
	}

	userID, err := uuid.Parse(userIDVal.(string))
	if err != nil {
		c.JSON(http.StatusUnauthorized, gin.H{"error": "userID tidak valid"})
		return
	}

	user, err := h.authService.Me(userID)
	if err != nil {
		c.JSON(http.StatusNotFound, gin.H{"error": "user tidak ditemukan"})
		return
	}

	c.JSON(http.StatusOK, user)
}

// Logout godoc
// @Summary Logout dan hapus refresh token
// @Tags Auth
// @Produce json
// @Success 200 {object} MessageResponse
// @Failure 400 {object} ErrorResponse
// @Router /auth/logout [post]
func (h *authHandler) Logout(c *gin.Context) {
	rt, err := c.Cookie("refresh_token")
	if err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"error": "refresh token tidak ada"})
		return
	}
	decoded, decodeErr := url.QueryUnescape(rt)
	if decodeErr == nil {
		rt = decoded
	}
	if err := h.authService.Logout(rt); err != nil {
		setAuthCookie(c, "refresh_token", "", -1)
		setAuthCookie(c, "access_token", "", -1)
		c.JSON(http.StatusUnauthorized, gin.H{"error": "refresh token tidak valid"})
		return
	}
	setAuthCookie(c, "refresh_token", "", -1)
	setAuthCookie(c, "access_token", "", -1)
	c.JSON(http.StatusOK, gin.H{"message": "logout berhasil"})
}

// ForgotPassword godoc
// @Summary Kirim permintaan reset password
// @Tags Auth
// @Accept json
// @Produce json
// @Param request body auth.ForgotPasswordRequest true "Email user"
// @Success 200 {object} MessageResponse
// @Failure 400 {object} ErrorResponse
// @Router /auth/forgot-password [post]
func (h *authHandler) ForgotPassword(c *gin.Context) {
	var req auth.ForgotPasswordRequest
	if err := c.ShouldBindJSON(&req); err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"error": "email tidak valid"})
		return
	}
	if err := h.authService.ForgotPassword(c.Request.Context(), req.Email); err != nil {
		log.Printf("[auth] gagal memproses forgot-password: %v", err)
		c.JSON(http.StatusInternalServerError, gin.H{"error": "gagal memproses permintaan reset password"})
		return
	}
	c.JSON(http.StatusOK, gin.H{
		"message": "Jika email terdaftar, instruksi reset password telah dikirim",
	})
}

// VerifyEmail godoc
// @Summary Verifikasi email akun dengan token
// @Tags Auth
// @Accept json
// @Produce json
// @Param request body auth.VerifyEmailRequest true "Token verifikasi email"
// @Success 200 {object} MessageResponse
// @Failure 400 {object} ErrorResponse
// @Router /auth/verify-email [post]
func (h *authHandler) VerifyEmail(c *gin.Context) {
	var req auth.VerifyEmailRequest
	if err := c.ShouldBindJSON(&req); err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"error": "token verifikasi tidak valid"})
		return
	}
	if err := h.authService.VerifyEmail(req.Token); err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"error": err.Error()})
		return
	}
	c.JSON(http.StatusOK, gin.H{"message": "Email berhasil diverifikasi. Silakan login."})
}

// ResendVerification godoc
// @Summary Kirim ulang email verifikasi
// @Tags Auth
// @Accept json
// @Produce json
// @Param request body auth.ResendVerificationRequest true "Email user"
// @Success 200 {object} MessageResponse
// @Failure 400 {object} ErrorResponse
// @Failure 429 {object} ErrorResponse
// @Router /auth/resend-verification [post]
func (h *authHandler) ResendVerification(c *gin.Context) {
	var req auth.ResendVerificationRequest
	if err := c.ShouldBindJSON(&req); err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"error": "email tidak valid"})
		return
	}
	if err := h.authService.ResendVerificationEmail(c.Request.Context(), req.Email); err != nil {
		if errors.Is(err, auth.ErrVerificationCooldown) {
			c.JSON(http.StatusTooManyRequests, gin.H{
				"error": err.Error(),
				"code":  "VERIFICATION_COOLDOWN",
			})
			return
		}
		log.Printf("[auth] gagal mengirim ulang verifikasi email: %v", err)
		c.JSON(http.StatusInternalServerError, gin.H{"error": "gagal mengirim ulang email verifikasi"})
		return
	}
	c.JSON(http.StatusOK, gin.H{
		"message": "Jika email terdaftar dan belum diverifikasi, tautan verifikasi baru telah dikirim.",
	})
}

// ResetPassword godoc
// @Summary Reset password dengan token
// @Tags Auth
// @Accept json
// @Produce json
// @Param request body auth.ResetPasswordRequest true "Token dan password baru"
// @Success 200 {object} MessageResponse
// @Failure 400 {object} ErrorResponse
// @Router /auth/reset-password [post]
func (h *authHandler) ResetPassword(c *gin.Context) {
	var req auth.ResetPasswordRequest
	if err := c.ShouldBindJSON(&req); err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"error": "input reset password tidak valid"})
		return
	}
	if err := h.authService.ResetPassword(req); err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"error": err.Error()})
		return
	}
	c.JSON(http.StatusOK, gin.H{"message": "password berhasil direset"})
}
