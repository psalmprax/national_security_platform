// Command nsp-admin does the one-off administration a deployment needs
// before go-live:
//
//	nsp-admin create-admin -phone +233201234567 -name "Ama Mensah"
//	nsp-admin set-password -phone +233201234567
//	nsp-admin remove-demo [-dry-run] [-nigerian-agencies]
//	nsp-admin exchange-key
//
// On a shared installation serving several countries or organisations
// (internal/tenancy), connected as a database administrator
// (NSP_PLATFORM_DATABASE_URL, else DATABASE_URL):
//
//	nsp-admin tenant create -code gh -country GH -name Ghana [-host gh.nsp.example.org] [-region africa-west]
//	                        [-admin-phone +233… -admin-name "…"]
//	nsp-admin tenant list
//	nsp-admin tenant render -code gh [-domain nsp.example.org] [-db-host …] [-out infra/shared/tenants/gh]
//	nsp-admin tenant remove -code gh -confirm gh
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
	"national_security_platform/backend/core-api/internal/exchange"
	"national_security_platform/backend/core-api/internal/geo"
	"national_security_platform/backend/core-api/internal/push"
)

const minPasswordLength = 12

func usage() {
	fmt.Fprintln(os.Stderr, `usage:
  nsp-admin create-admin -phone +<number> -name "<full name>" [-role SYSTEM_ADMIN] [-clearance SECRET]
  nsp-admin set-password -phone +<number>
  nsp-admin remove-demo [-dry-run] [-nigerian-agencies]
  nsp-admin tenant create|list|render|remove …   (create writes credentials to a protected file)`)
	os.Exit(2)
}

func main() {
	if len(os.Args) < 2 {
		usage()
	}
	cmd, args := os.Args[1], os.Args[2:]
	if cmd == "tenant" {
		runTenant(args)
		return
	}
	if cmd == "country-bounds" {
		// For tools/tiles/make-tiles.sh: the country's bounds (lon/lat), with
		// a margin in degrees so streets just across the border are there.
		fs := flag.NewFlagSet(cmd, flag.ExitOnError)
		country := fs.String("country", "", "ISO 3166-1 alpha-2")
		margin := fs.Float64("margin", 0.5, "degrees added on every side")
		_ = fs.Parse(args)
		c, ok := geo.Lookup(*country)
		if !ok {
			log.Fatalf("unknown country %q", *country)
		}
		b := c.Bounds
		fmt.Printf("%.4f,%.4f,%.4f,%.4f\n", max(-180, b[0]-*margin), max(-90, b[1]-*margin), min(180, b[2]+*margin), min(90, b[3]+*margin))
		return
	}
	if cmd == "vapid-key" {
		// For push without Firebase (UnifiedPush): identifies the deployment
		// to push servers that ask for it.
		priv, pub, err := push.NewVAPIDKey()
		if err != nil {
			log.Fatal(err)
		}
		fmt.Printf("NSP_VAPID_KEY=%s\n# public key (sent to apps automatically): %s\n", priv, pub)
		return
	}
	if cmd == "exchange-key" {
		// A key for sharing incidents with partner deployments: the seed
		// goes in this deployment's secrets, the public key to partners.
		seed, pub, err := exchange.NewKey()
		if err != nil {
			log.Fatal(err)
		}
		fmt.Printf("NSP_EXCHANGE_KEY=%s\nPUBLIC_KEY=%s\n", seed, pub)
		return
	}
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
		id := createAdmin(ctx, *phone, *name, *role, *clearance)
		fmt.Printf("created %s (%s, %s) for %s, id %s\n", *phone, *role, *clearance, *name, id)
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

// createAdmin makes an active account with a password read by
// readPassword, and returns its ID.
func createAdmin(ctx context.Context, phone, name, role, clearance string) uuid.UUID {
	if !strings.HasPrefix(phone, "+") || strings.TrimSpace(name) == "" {
		log.Fatal("give -phone in international form (+...) and -name")
	}
	hash := readPassword()
	id := uuid.New()
	_, err := db.Pool.Exec(ctx, `
		INSERT INTO users (id, phone_number, full_name, role, clearance_level, status, password_hash, trust_score, hierarchy_weight)
		VALUES ($1, $2, $3, $4, $5, 'ACTIVE', $6, 1.0, 95)`, id, phone, name, role, clearance, hash)
	if err != nil {
		log.Fatalf("creating the account: %v", err)
	}
	return id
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
