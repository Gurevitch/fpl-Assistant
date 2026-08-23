package main

import (
	"context"
	"log"
	"net/http"
	"os"
	"strconv"
	"time"

	"bitbucket.org/Local/fpl-assistant/backend/internal/config"
	"bitbucket.org/Local/fpl-assistant/backend/internal/network"
	v1 "bitbucket.org/Local/fpl-assistant/backend/internal/network/v1"
	"bitbucket.org/Local/fpl-assistant/backend/internal/notify"
	"bitbucket.org/Local/fpl-assistant/backend/internal/repository"
	"bitbucket.org/Local/fpl-assistant/backend/internal/watcher"
	"github.com/joho/godotenv"
)

func main() {
	err := godotenv.Load()
	if err != nil {
		log.Printf("⚠️ Could not load .env file: %v", err)
	}

	// Create application context
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()

	// Load configuration
	cfg := config.LoadConfig()
	// Initialize database
	repository.InitDB(ctx, &cfg.Database)

	// Wire the notification channel. Without credentials this stays a no-op, so
	// the server runs perfectly well unconfigured.
	startNotifications(ctx)

	// Set up router and start server
	router := network.NewRouter()

	log.Println("🚀 Server running at http://localhost:8080")
	if err := http.ListenAndServe(":8080", router); err != nil {
		log.Fatalf("❌ Server crashed: %v", err)
	}
}

// startNotifications configures the messaging channel and, if one is available,
// starts the background watcher that pushes changes to the manager's phone.
func startNotifications(ctx context.Context) {
	wa, ok := notify.WhatsAppFromEnv()
	if !ok {
		log.Println("ℹ️ WhatsApp not configured — alerts disabled " +
			"(set WHATSAPP_PHONE_NUMBER_ID, WHATSAPP_RECIPIENT, WHATSAPP_ACCESS_TOKEN)")
		return
	}
	v1.Notifier = wa
	log.Println("✅ WhatsApp notifications enabled")

	entryID := envInt("FPL_ENTRY_ID", 0)
	if entryID == 0 {
		log.Println("⚠️ FPL_ENTRY_ID not set — squad alerts will be skipped, watchlist only")
	}

	w := watcher.New(repository.DB, wa, entryID)
	go w.Run(ctx, time.Duration(envInt("WATCH_INTERVAL_MINUTES", 15))*time.Minute)
}

func envInt(key string, def int) int {
	if raw := os.Getenv(key); raw != "" {
		if v, err := strconv.Atoi(raw); err == nil {
			return v
		}
	}
	return def
}
