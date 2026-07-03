// `cortex license` — vendor-side tooling only. Generates the Ed25519 keypair
// and signs license files; never talks to a running Core or Postgres. The
// private key must stay on the vendor's machine — anyone holding it can mint
// a valid license for any instance.
package main

import (
	"encoding/json"
	"fmt"
	"os"
	"strconv"
	"strings"
	"time"

	"github.com/allrivenjs/cortex/core/internal/license"
)

func licenseUsage() {
	fmt.Fprintln(os.Stderr, `usage: cortex license <command>

  keygen                                    generate an Ed25519 keypair (prints pub + priv, base64)

  sign --instance <id> --org <name> --plan <plan> --expires <when>
       [--features <csv>] --privkey <base64|@file> [--out <path>]
                                            sign a license file (prints JSON, or writes --out)

  --expires accepts an RFC3339 timestamp (2027-01-01T00:00:00Z) or a
  relative duration in days, e.g. 365d

Keep the private key OFF this machine's shell history and version control —
store it in a password manager or secrets vault. Anyone holding it can mint
a valid license for any instance.`)
}

func runLicense(args []string) error {
	if len(args) == 0 {
		licenseUsage()
		os.Exit(2)
	}
	switch args[0] {
	case "keygen":
		return licenseKeygen()
	case "sign":
		return licenseSign(args[1:])
	default:
		licenseUsage()
		os.Exit(2)
		return nil
	}
}

func licenseKeygen() error {
	pub, priv, err := license.GenerateKeypair()
	if err != nil {
		return err
	}
	fmt.Println("public key  (bake into the binary / set CORTEX_LICENSE_PUBKEY on instances):")
	fmt.Println(" ", pub)
	fmt.Println()
	fmt.Println("private key (keep OFF this machine — store in a password manager / vault):")
	fmt.Println(" ", priv)
	return nil
}

func licenseSign(args []string) error {
	var instance, org, plan, expires, features, privkey, out string
	flags := map[string]*string{
		"--instance": &instance, "--org": &org, "--plan": &plan,
		"--expires": &expires, "--features": &features, "--privkey": &privkey, "--out": &out,
	}
	if _, err := parseFlags(args, flags); err != nil {
		return err
	}
	if instance == "" || org == "" || plan == "" || expires == "" || privkey == "" {
		return fmt.Errorf("--instance, --org, --plan, --expires and --privkey are required")
	}

	expiresAt, err := parseExpires(expires)
	if err != nil {
		return fmt.Errorf("--expires: %w", err)
	}

	priv := privkey
	if strings.HasPrefix(privkey, "@") {
		b, err := os.ReadFile(privkey[1:])
		if err != nil {
			return fmt.Errorf("read --privkey file: %w", err)
		}
		priv = strings.TrimSpace(string(b))
	}

	var featureList []string
	if features != "" {
		featureList = strings.Split(features, ",")
	}

	file, err := license.Sign(priv, license.Payload{
		InstanceID: instance,
		Org:        org,
		Plan:       plan,
		ExpiresAt:  expiresAt,
		Features:   featureList,
	})
	if err != nil {
		return err
	}

	body, err := json.MarshalIndent(file, "", "  ")
	if err != nil {
		return err
	}
	if out == "" {
		fmt.Println(string(body))
		return nil
	}
	return os.WriteFile(out, body, 0o644)
}

// parseExpires accepts an RFC3339 timestamp or a relative "<N>d" duration.
func parseExpires(s string) (time.Time, error) {
	if strings.HasSuffix(s, "d") {
		days, err := strconv.Atoi(strings.TrimSuffix(s, "d"))
		if err != nil {
			return time.Time{}, fmt.Errorf("invalid relative duration %q (want e.g. 365d)", s)
		}
		return time.Now().AddDate(0, 0, days), nil
	}
	return time.Parse(time.RFC3339, s)
}
