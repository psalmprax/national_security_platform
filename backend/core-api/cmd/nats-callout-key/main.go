// Command nats-callout-key creates the key pair that signs broker logins.
//
//	go run ./cmd/nats-callout-key
//
// Put the public key in NATS_CALLOUT_ISSUER (read by infra/nats/nats.conf)
// and the seed in NATS_CALLOUT_SEED (read by core-api). Keep the seed secret:
// whoever holds it can let any client onto the broker.
package main

import (
	"fmt"
	"os"

	"github.com/nats-io/nkeys"
)

func main() {
	kp, err := nkeys.CreateAccount()
	if err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(1)
	}
	seed, _ := kp.Seed()
	pub, _ := kp.PublicKey()
	fmt.Printf("NATS_CALLOUT_ISSUER=%s\nNATS_CALLOUT_SEED=%s\n", pub, seed)
}
