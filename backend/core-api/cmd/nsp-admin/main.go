// Command nsp-admin does the one-off administration a deployment needs
// before go-live:
//
//	nsp-admin create-admin -phone +233201234567 -name "Ama Mensah"
//	nsp-admin set-password -phone +233201234567
//	nsp-admin remove-demo [-dry-run] [-nigerian-agencies]
//
// Passwords are read from NSP_ADMIN_PASSWORD or, if unset, from the first
// line of standard input; never from the command line, where they would
// end up in the shell history. It reads DATABASE_URL and runs the
// migrations first.
package main

import (
	"bufio"
	"context"
	"errors"
	"flag"
	"fmt"
	"log"
	"os"
	"strings"
	"time"

	"github.com/google/uuid"
	"golang.org/x/crypto/bcrypt"

	"national_security_platform/backend/core-api/internal/db"
	"national_security_platform/backend/core-api/internal/demodata"
	"national_security_platform/backend/core-api/internal/geo"
)

const minPasswordLength = 12

func usage() {
	fmt.Fprintln(os.Stderr, `usage:
  nsp-admin create-admin -phone +<number> -name "<full name>" [-role SYSTEM_ADMIN] [-clearance SECRET]
  nsp-admin set-password -phone +<number>
  nsp-admin remove-demo [-dry-run] [-nigerian-agencies]`)
	os.Exit(2)
}

func main() {
	if len(os.Args) < 2 {
		usage()
	}
	cmd, args := os.Args[1], os.Args[2:]
	fs := flag.NewFlagSet(cmd, flag.ExitOnError)
	phone := fs.String("phone", "", "phone number in international form, e.g. +233201234567")
	name := fs.String("name", "", "full name")
	role := fs.String("role", "SYSTEM_ADMIN", "role")
	clearance := fs.String("clearance", "SECRET", "clearance level")
	dryRun := fs.Bool("dry-run", false, "count what would be removed, change nothing")
	ngAgencies := fs.Bool("nigerian-agencies", false, "also remove Nigeria's seeded national agencies (for a deployment outside Nigeria)")
	_ = fs.Parse(args)

	if err := db.InitDB(); err != nil {
		log.Fatalf("database: %v", err)
	}
	if err := db.RunMigrations(); err != nil {
		log.Fatalf("migrations: %v", err)
	}
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Minute)
	defer cancel()

	switch cmd {
	case "create-admin":
		if !strings.HasPrefix(*phone, "+") || strings.TrimSpace(*name) == "" {
			log.Fatal("give -phone in international form (+...) and -name")
		}
		hash := readPassword()
		id := uuid.New()
		_, err := db.Pool.Exec(ctx, `
			INSERT INTO users (id, phone_number, full_name, role, clearance_level, status, password_hash, trust_score, hierarchy_weight)
			VALUES ($1, $2, $3, $4, $5, 'ACTIVE', $6, 1.0, 95)`, id, *phone, *name, *role, *clearance, hash)
		if err != nil {
			log.Fatalf("creating the account: %v", err)
		}
		fmt.Printf("created %s (%s, %s) for %s\n", *phone, *role, *clearance, *name)
	case "set-password":
		if !strings.HasPrefix(*phone, "+") {
			log.Fatal("give -phone in international form (+...)")
		}
		hash := readPassword()
		tag, err := db.Pool.Exec(ctx, `UPDATE users SET password_hash = $2 WHERE phone_number = $1 AND status <> 'REMOVED'`, *phone, hash)
		if err != nil {
			log.Fatalf("setting the password: %v", err)
		}
		if tag.RowsAffected() == 0 {
			log.Fatalf("no account with phone %s", *phone)
		}
		fmt.Printf("password set for %s; sign in again on every device\n", *phone)
	case "remove-demo":
		if c, err := geo.DeploymentCountry(); err == nil && c.ISO2 != "NG" && !*ngAgencies {
			fmt.Printf("note: this deployment serves %s; add -nigerian-agencies to remove Nigeria's seeded agencies too\n", c.Name)
		}
		rep, err := demodata.Remove(ctx, db.Pool, demodata.Options{DryRun: *dryRun, NigerianAgencies: *ngAgencies})
		if err != nil {
			log.Fatalf("removing demo data: %v", err)
		}
		verb := "removed"
		if *dryRun {
			verb = "would remove"
		}
		fmt.Printf("%s: %s\n", verb, rep)
		if !*dryRun {
			fmt.Println("restart core-api so signed-in demo sessions end")
		}
	default:
		usage()
	}
}

// readPassword reads, checks and hashes the new password.
func readPassword() string {
	pw := os.Getenv("NSP_ADMIN_PASSWORD")
	if pw == "" {
		fmt.Fprint(os.Stderr, "new password: ")
		line, err := bufio.NewReader(os.Stdin).ReadString('\n')
		if err != nil && !errors.Is(err, os.ErrClosed) && line == "" {
			log.Fatal("no password given (set NSP_ADMIN_PASSWORD or type it)")
		}
		pw = strings.TrimRight(line, "\r\n")
	}
	if err := checkPassword(pw); err != nil {
		log.Fatal(err)
	}
	hash, err := bcrypt.GenerateFromPassword([]byte(pw), bcrypt.DefaultCost)
	if err != nil {
		log.Fatal(err)
	}
	return string(hash)
}

func checkPassword(pw string) error {
	if len(pw) < minPasswordLength {
		return fmt.Errorf("the password must be at least %d characters", minPasswordLength)
	}
	switch strings.ToLower(pw) {
	case "password", "password123", "passwordpassword", "123456789012":
		return fmt.Errorf("that password is too common")
	}
	return nil
}
