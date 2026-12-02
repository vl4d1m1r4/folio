// Command backfill-media generates thumbnails, social preview images and
// dimensions for media uploaded before variant generation existed.
// It is safe to re-run.
package main

import (
	"context"
	"flag"
	"fmt"
	"log"
	"os"

	"github.com/joho/godotenv"

	"folio/internal/db"
	"folio/internal/media"
	"folio/internal/models"
)

func envOr(key, def string) string {
	if v := os.Getenv(key); v != "" {
		return v
	}
	return def
}

func main() {
	_ = godotenv.Load()
	dbPath := flag.String("db", envOr("DB_PATH", "./blog.db"), "Path to SQLite database")
	uploadDir := flag.String("uploads", envOr("UPLOAD_DIR", "./uploads"), "Upload directory")
	flag.Parse()

	database, err := db.Open(*dbPath)
	if err != nil {
		log.Fatalf("open database: %v", err)
	}
	defer database.Close()

	processed, failed, err := media.Backfill(context.Background(), models.NewRepository(database), *uploadDir, media.CWebP, os.Stdout)
	if err != nil {
		log.Fatal(err)
	}
	fmt.Printf("processed %d, failed %d\n", processed, failed)
	if failed > 0 {
		os.Exit(1)
	}
}
