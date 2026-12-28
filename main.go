package main

import (
	"catatan-keuangan/config"
	"catatan-keuangan/database"
	"catatan-keuangan/handler"
	"catatan-keuangan/middleware"
	"catatan-keuangan/routes"
	"flag"
	"log"
	"net/http"
	"os"
	"strings"
	"time"

	_ "catatan-keuangan/docs"

	"github.com/gin-gonic/gin"
	swaggerFiles "github.com/swaggo/files"
	ginSwagger "github.com/swaggo/gin-swagger"
)

// @title Natakas API
// @version 1.0
// @description Swagger documentation untuk layanan Natakas. Import file JSON-nya ke Postman untuk koleksi otomatis.
// @BasePath /api/v1
// @schemes http https
// @securityDefinitions.apikey BearerAuth
// @in header
// @name Authorization
func main() {
	healthcheck := flag.Bool("healthcheck", false, "run HTTP healthcheck against local server and exit")
	flag.Parse()

	config.LoadConfig()
	if *healthcheck {
		runHealthcheck(config.Cfg.AppPort)
		return
	}

	database.ConnectDB()

	if config.Cfg.AppEnv == "production" {
		gin.SetMode(gin.ReleaseMode)
	}

	r := gin.Default()
	r.MaxMultipartMemory = 8 << 20 // 8 MB buffer memory sebelum spill ke temp file
	if err := r.SetTrustedProxies(config.Cfg.TrustedProxies); err != nil {
		log.Fatalf("gagal mengatur trusted proxies: %v", err)
	}

	r.Use(middleware.RequestBodyLimitMiddleware(
		middleware.DefaultMaxJSONBodyBytes,
		middleware.DefaultMaxMultipartBodyBytes,
	))
	r.Use(middleware.CORSMiddleware())

	// Hanya avatar publik yang disajikan via endpoint publik terkontrol.
	// Lampiran transaksi (uploads/attachments) WAJIB diakses via authenticated endpoint /api/v1/attachments/:id.
	r.GET("/uploads/avatars/:filename", handler.ServePublicAvatar("uploads/avatars"))

	if config.Cfg.EnableSwagger {
		r.GET("/swagger/*any", ginSwagger.WrapHandler(swaggerFiles.Handler))
	}

	routes.InitRoutes(r)
	log.Println("Server berjalan di", config.Cfg.AppPort)
	if err := r.Run(config.Cfg.AppPort); err != nil {
		log.Fatal("Gagal menjalankan server", err)
	}
}

func runHealthcheck(appPort string) {
	port := strings.TrimSpace(appPort)
	if port == "" {
		port = ":8080"
	}
	if !strings.HasPrefix(port, ":") {
		if idx := strings.LastIndex(port, ":"); idx >= 0 {
			port = port[idx:]
		} else {
			port = ":" + port
		}
	}
	client := &http.Client{Timeout: 3 * time.Second}
	resp, err := client.Get("http://127.0.0.1" + port + "/healthz")
	if err != nil {
		os.Exit(1)
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		os.Exit(1)
	}
	os.Exit(0)
}
