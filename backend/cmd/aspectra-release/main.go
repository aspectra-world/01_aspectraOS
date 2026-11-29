// aspectra-release builds and signs aspectraOS update packages.
//
//	aspectra-release keygen  PRIVATE_KEY_FILE PUBLIC_KEY_FILE
//	aspectra-release pack    --version V --bin aspectrad --catalog DIR --out FILE.tar.gz
//	aspectra-release sign    PRIVATE_KEY_FILE FILE.tar.gz      (writes FILE.tar.gz.sig)
//	aspectra-release verify  PUBLIC_KEY_FILE FILE.tar.gz
//
// The private key may also come from $ASPECTRA_SIGNING_KEY (base64), e.g. a
// GitHub Actions secret; pass "-" as PRIVATE_KEY_FILE then.
package main

import (
	"archive/tar"
	"compress/gzip"
	"crypto/ed25519"
	"crypto/rand"
	"crypto/sha256"
	"encoding/base64"
	"encoding/hex"
	"flag"
	"fmt"
	"io"
	"io/fs"
	"os"
	"path/filepath"
	"strings"
	"time"

	"aspectra.local/aspectrad/internal/selfupdate"
)

func die(format string, a ...any) {
	fmt.Fprintf(os.Stderr, "aspectra-release: "+format+"\n", a...)
	os.Exit(1)
}

func main() {
	if len(os.Args) < 2 {
		die("usage: keygen | pack | sign | verify")
	}
	switch os.Args[1] {
	case "keygen":
		keygen(os.Args[2:])
	case "pack":
		pack(os.Args[2:])
	case "sign":
		sign(os.Args[2:])
	case "verify":
		verify(os.Args[2:])
	default:
		die("unknown command %q", os.Args[1])
	}
}

func keygen(a []string) {
	if len(a) != 2 {
		die("keygen PRIVATE PUBLIC")
	}
	if _, err := os.Stat(a[0]); err == nil {
		die("%s exists – refusing to overwrite a signing key", a[0])
	}
	pub, priv, err := ed25519.GenerateKey(rand.Reader)
	if err != nil {
		die("%v", err)
	}
	os.MkdirAll(filepath.Dir(a[0]), 0o700)
	os.MkdirAll(filepath.Dir(a[1]), 0o755)
	if err := os.WriteFile(a[0], []byte(base64.StdEncoding.EncodeToString(priv)+"\n"), 0o600); err != nil {
		die("%v", err)
	}
	if err := os.WriteFile(a[1], []byte(base64.StdEncoding.EncodeToString(pub)+"\n"), 0o644); err != nil {
		die("%v", err)
	}
	fmt.Println("private key:", a[0], "(keep secret, never commit)")
	fmt.Println("public key: ", a[1])
}

func fileSHA(p string) string {
	f, err := os.Open(p)
	if err != nil {
		die("%v", err)
	}
	defer f.Close()
	h := sha256.New()
	io.Copy(h, f)
	return hex.EncodeToString(h.Sum(nil))
}

func sign(a []string) {
	if len(a) != 2 {
		die("sign PRIVATE FILE")
	}
	var raw string
	if a[0] == "-" {
		raw = os.Getenv("ASPECTRA_SIGNING_KEY")
	} else {
		b, err := os.ReadFile(a[0])
		if err != nil {
			die("%v", err)
		}
		raw = string(b)
	}
	key, err := base64.StdEncoding.DecodeString(strings.TrimSpace(raw))
	if err != nil || len(key) != ed25519.PrivateKeySize {
		die("invalid private key")
	}
	sum := fileSHA(a[1])
	sig := ed25519.Sign(ed25519.PrivateKey(key), selfupdate.SignMessage(sum))
	if err := os.WriteFile(a[1]+".sig", []byte(base64.StdEncoding.EncodeToString(sig)+"\n"), 0o644); err != nil {
		die("%v", err)
	}
	fmt.Printf("%s.sig (sha256 %s)\n", a[1], sum)
}

func verify(a []string) {
	if len(a) != 2 {
		die("verify PUBLIC FILE")
	}
	pub, err := os.ReadFile(a[0])
	if err != nil {
		die("%v", err)
	}
	sig, err := os.ReadFile(a[1] + ".sig")
	if err != nil {
		die("%v", err)
	}
	if err := selfupdate.Verify(string(pub), fileSHA(a[1]), string(sig)); err != nil {
		die("%v", err)
	}
	fmt.Println("signature OK")
}

func pack(a []string) {
	fl := flag.NewFlagSet("pack", flag.ExitOnError)
	version := fl.String("version", "", "")
	bin := fl.String("bin", "", "")
	catalog := fl.String("catalog", "", "")
	out := fl.String("out", "", "")
	fl.Parse(a)
	if *version == "" || *bin == "" || *catalog == "" || *out == "" {
		die("pack --version V --bin FILE --catalog DIR --out FILE")
	}
	f, err := os.Create(*out)
	if err != nil {
		die("%v", err)
	}
	gz := gzip.NewWriter(f)
	tw := tar.NewWriter(gz)
	// fixed timestamps/owners: same inputs → same package
	mtime := time.Unix(0, 0)
	add := func(name string, mode int64, data []byte) {
		h := &tar.Header{Name: name, Mode: mode, Size: int64(len(data)), ModTime: mtime, Typeflag: tar.TypeReg, Format: tar.FormatPAX}
		if err := tw.WriteHeader(h); err != nil {
			die("%v", err)
		}
		tw.Write(data)
	}
	addDir := func(name string) {
		tw.WriteHeader(&tar.Header{Name: name + "/", Mode: 0o755, ModTime: mtime, Typeflag: tar.TypeDir, Format: tar.FormatPAX})
	}
	add("VERSION", 0o644, []byte(*version+"\n"))
	b, err := os.ReadFile(*bin)
	if err != nil {
		die("%v", err)
	}
	add("aspectrad", 0o755, b)
	addDir("catalog")
	err = filepath.WalkDir(*catalog, func(p string, d fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		rel, _ := filepath.Rel(*catalog, p)
		if rel == "." {
			return nil
		}
		name := "catalog/" + filepath.ToSlash(rel)
		if d.IsDir() {
			addDir(name)
			return nil
		}
		if !d.Type().IsRegular() {
			return fmt.Errorf("%s: only regular files allowed", p)
		}
		data, err := os.ReadFile(p)
		if err != nil {
			return err
		}
		add(name, 0o644, data)
		return nil
	})
	if err != nil {
		die("%v", err)
	}
	if err := tw.Close(); err != nil {
		die("%v", err)
	}
	gz.Close()
	f.Close()
	fmt.Printf("%s (sha256 %s)\n", *out, fileSHA(*out))
}
