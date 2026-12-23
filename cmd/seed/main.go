// Command seed explicitly provisions a new admin; it never resets a password.
package main

import (
	"database/sql"
	_ "github.com/lib/pq"
	"github.com/swiftlead/backend-swiftlet/internal/auth"
	"log"
	"net/mail"
	"os"
)

func main() {
	dsn, email, password := os.Getenv("POSTGRES_DSN"), os.Getenv("SEED_ADMIN_EMAIL"), os.Getenv("SEED_ADMIN_PASSWORD")
	addr, err := mail.ParseAddress(email)
	if dsn == "" || err != nil || addr.Address != email || len(password) < 16 || auth.ValidatePasswordStrength(password) != nil {
		log.Fatal("set POSTGRES_DSN, SEED_ADMIN_EMAIL and a strong SEED_ADMIN_PASSWORD (16+ characters)")
	}
	hash, err := auth.HashPassword(password)
	if err != nil {
		log.Fatal("invalid admin password")
	}
	db, err := sql.Open("postgres", dsn)
	if err != nil {
		log.Fatal("invalid database configuration")
	}
	defer db.Close()
	_, err = db.Exec(`INSERT INTO users(name,email,password_hash,role) VALUES ('Administrator',$1,$2,'admin')`, email, hash)
	if err != nil {
		log.Fatal("admin creation failed; check migrations and duplicate accounts")
	}
	log.Print("admin created")
}
