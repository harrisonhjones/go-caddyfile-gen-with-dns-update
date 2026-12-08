// Copyright (c) Harrison Jones <harrison@hhj.me>
// SPDX-License-Identifier: MIT

package main

import (
	"context"
	_ "embed"
	"encoding/json"
	"fmt"
	htmltemplate "html/template"
	"io"
	"log"
	"net/netip"
	"os"
	"os/exec"
	"path/filepath"
	"sort"
	"strings"
	"text/template"
	"time"

	"github.com/libdns/libdns"
	"github.com/libdns/libdns/libdnstest/example"
	"github.com/libdns/unifi"
	"harrisonhjones.com/go-common/bind"
)

type DNSProvider interface {
	libdns.RecordDeleter
	libdns.RecordAppender
	libdns.RecordGetter
	libdns.RecordSetter
}

//go:embed caddyfile.tmpl
var caddyfileTmpl string

//go:embed index.html.tmpl
var indexHTMLTmpl string

const (
	configFile = "config.json"
	outputFile = "Caddyfile"

	domain       = "5058cl.hhj.me"
	internalCIDR = "192.168.0.0/24"
	hostIP       = "192.168.0.123"
	certFile     = "/etc/caddy/cert.pem"
	keyFile      = "/etc/caddy/key.pem"

	unifiHostIP   = "192.168.0.1"
	defaultDNSTTL = 0 // auto
)

// Site describes a single subdomain to proxy.
type Site struct {
	Subdomain     string   `json:"subdomain"`
	External      bool     `json:"external"`
	Addr          string   `json:"addr"`
	Icon          string   `json:"icon"`           // http/https URL or local image path
	IconURL       string   `json:"-"`              // rendered icon source, populated during generation
	InternalPaths []string `json:"internal-paths"` // paths that remain internal-only when external is true
	BlockPaths    []string `json:"block-paths"`    // paths blocked for all clients, regardless of network or mTLS
	AllowPaths    []string `json:"allow-paths"`    // if set, every other path is blocked for all clients
	Description   string   `json:"description"`    // optional; shown beneath the site's link on the index page
	ManageDNS     *bool    `json:"manage-dns"`     // default: true
	Proxy         *bool    `json:"proxy"`          // default: true; if false, skips Caddyfile entry but still manages DNS
	Mtls          bool     `json:"mtls"`           // require a client certificate signed by Config.MtlsCA
}

// Config holds all settings loaded from config.json.
type Config struct {
	CaddyWebRoot   string `json:"caddy-webroot"`
	LocalWebRoot   string `json:"local-webroot"`
	Addr           string `json:"addr"`             // DNS A record value for proxied sites (i.e. the Caddy server's IP)
	CaddyFmt       *bool  `json:"caddy-fmt"`        // pointer so we can detect absence and default to true
	MtlsCA         string `json:"mtls-ca"`          // CA file on the Caddy host used to verify client certificates
	HomeMtls       bool   `json:"home-mtls"`        // require a client certificate for the apex home page only
	MtlsLeafFolder string `json:"mtls-leaf-folder"` // optional: Caddy-host folder of pinned client certs (*.pem); only these are accepted
	Sites          []Site `json:"sites"`
	UnifiAPIKey    string `env:"UNIFI_API_KEY"`
	UnifiSiteId    string `env:"UNIFI_SITE_ID"`
}

// Validate checks that all required Config fields are non-zero.
func (c Config) Validate(_ context.Context) error {
	var missing []string
	if c.CaddyWebRoot == "" {
		missing = append(missing, "caddy-webroot")
	}
	if c.LocalWebRoot == "" {
		missing = append(missing, "local-webroot")
	}
	if c.Addr == "" {
		missing = append(missing, "addr")
	}
	if len(c.Sites) == 0 {
		missing = append(missing, "sites")
	}
	if c.MtlsCA == "" {
		needsMtlsCA := c.HomeMtls
		for _, site := range c.Sites {
			if site.Mtls && (site.Proxy == nil || *site.Proxy) {
				needsMtlsCA = true
				break
			}
		}
		if needsMtlsCA {
			missing = append(missing, "mtls-ca (required when home-mtls or any proxied site has mtls=true)")
		}
	}
	if len(missing) > 0 {
		return fmt.Errorf("missing required config field(s): %s", strings.Join(missing, ", "))
	}
	return nil
}

func loadConfig(path string) (Config, error) {
	f, err := os.Open(path)
	if err != nil {
		return Config{}, fmt.Errorf("open %s: %w", path, err)
	}
	defer f.Close()

	var cfg Config
	if err := json.NewDecoder(f).Decode(&cfg); err != nil {
		return Config{}, fmt.Errorf("decode %s: %w", path, err)
	}

	// Default caddy-fmt to true if not specified.
	if cfg.CaddyFmt == nil {
		t := true
		cfg.CaddyFmt = &t
	}

	if err := bind.FromEnv(context.Background(), &cfg); err != nil {
		return Config{}, fmt.Errorf("failed to bind from env: %w", err)
	}

	return cfg, nil
}

// caddyfileData is the data passed to caddyfile.tmpl.
type caddyfileData struct {
	Domain         string
	InternalCIDR   string
	CertFile       string
	KeyFile        string
	WebRoot        string
	MtlsCA         string
	HomeMtls       bool
	MtlsLeafFolder string
	Sites          []Site
	MtlsSites      []Site
}

// newCaddyfileData builds template data, separating proxied mTLS sites so they
// can be emitted as exact-host blocks outside the wildcard block.
func newCaddyfileData(cfg Config) caddyfileData {
	data := caddyfileData{
		Domain:         domain,
		InternalCIDR:   internalCIDR,
		CertFile:       certFile,
		KeyFile:        keyFile,
		WebRoot:        cfg.CaddyWebRoot,
		MtlsCA:         cfg.MtlsCA,
		HomeMtls:       cfg.HomeMtls,
		MtlsLeafFolder: cfg.MtlsLeafFolder,
		Sites:          cfg.Sites,
	}
	for _, site := range cfg.Sites {
		if site.Mtls && (site.Proxy == nil || *site.Proxy) {
			data.MtlsSites = append(data.MtlsSites, site)
		}
	}
	return data
}

// withSortedSitesForIndex returns a copy of the template data with Sites sorted
// for the index page, leaving the original Caddyfile/DNS order untouched.
func (d caddyfileData) withSortedSitesForIndex() caddyfileData {
	d.Sites = append([]Site(nil), d.Sites...)
	sort.SliceStable(d.Sites, func(i, j int) bool {
		return strings.ToLower(d.Sites[i].Subdomain) < strings.ToLower(d.Sites[j].Subdomain)
	})
	return d
}

func templateFuncs() template.FuncMap {
	return template.FuncMap{
		"not":   func(b bool) bool { return !b },
		"proxy": func(s Site) bool { return s.Proxy == nil || *s.Proxy },
	}
}

func backupIfExists(path string) error {
	if _, err := os.Stat(path); os.IsNotExist(err) {
		return nil
	}
	backup := fmt.Sprintf("%s.%d.backup", path, time.Now().Unix())
	if err := os.Rename(path, backup); err != nil {
		return fmt.Errorf("backup %s: %w", path, err)
	}
	log.Printf("Backed up %s to %s", path, backup)
	return nil
}

func generate(tmplSrc, dest string, funcMap template.FuncMap, data any) error {
	tmpl, err := template.New("").Funcs(funcMap).Parse(tmplSrc)
	if err != nil {
		return fmt.Errorf("parse template for %s: %w", dest, err)
	}
	return executeTemplate(tmpl, dest, data)
}

// generateHTML renders the index page with html/template so site-provided
// text (e.g. descriptions and icon URLs) is escaped rather than interpreted as HTML.
func generateHTML(tmplSrc, dest string, funcMap template.FuncMap, data any) error {
	tmpl, err := htmltemplate.New("").Funcs(htmltemplate.FuncMap(funcMap)).Parse(tmplSrc)
	if err != nil {
		return fmt.Errorf("parse template for %s: %w", dest, err)
	}
	return executeTemplate(tmpl, dest, data)
}

type templateExecutor interface {
	Execute(w io.Writer, data any) error
}

func executeTemplate(tmpl templateExecutor, dest string, data any) error {
	f, err := os.Create(dest)
	if err != nil {
		return fmt.Errorf("create %s: %w", dest, err)
	}
	defer f.Close()
	if err := tmpl.Execute(f, data); err != nil {
		return fmt.Errorf("execute template for %s: %w", dest, err)
	}
	return nil
}

func main() {
	log.Printf("caddy-gen - Generate %s from %s", outputFile, configFile)

	cfg, err := loadConfig(configFile)
	if err != nil {
		log.Fatalf("error: %v", err)
	}

	if err := cfg.Validate(context.Background()); err != nil {
		log.Fatalf("error: invalid config: %v", err)
	}

	log.Printf("Loaded %d sites from %s", len(cfg.Sites), configFile)

	for _, site := range cfg.Sites {
		if (site.Proxy != nil && !*site.Proxy) && (site.ManageDNS != nil && !*site.ManageDNS) {
			log.Printf("WARN: site %s has proxy=false and manage-dns=false; this entry is a no-op", site.Subdomain)
		}
	}

	if err := resolveSiteIcons(cfg.Sites, filepath.Dir(configFile), cfg.LocalWebRoot); err != nil {
		log.Fatalf("error: prepare site icons: %v", err)
	}

	data := newCaddyfileData(cfg)

	funcs := templateFuncs()

	if err := backupIfExists(outputFile); err != nil {
		log.Fatalf("error: %v", err)
	}

	if err := generate(caddyfileTmpl, outputFile, funcs, data); err != nil {
		log.Fatalf("error: %v", err)
	}
	log.Printf("Wrote Caddyfile to %s", outputFile)

	indexDest := filepath.Join(cfg.LocalWebRoot, "index.html")
	if err := generateHTML(indexHTMLTmpl, indexDest, funcs, data.withSortedSitesForIndex()); err != nil {
		log.Fatalf("error: %v", err)
	}
	log.Printf("Wrote index page to %s", indexDest)

	if *cfg.CaddyFmt {
		log.Println("Formatting Caddyfile...")
		if out, err := exec.Command("caddy", "fmt", "--overwrite", outputFile).CombinedOutput(); err != nil {
			log.Printf("warning: caddy fmt failed: %v: %s", err, out)
		} else {
			log.Println("Caddyfile formatted.")
		}
	}

	var provider DNSProvider
	var usingExampleProvider = false
	if cfg.UnifiAPIKey == "" || cfg.UnifiSiteId == "" {
		log.Printf("WARN: No Unifi API Key or Site Id specified; manual update of DNS records is required")
		provider = example.New(domain)
		usingExampleProvider = true
	} else {
		provider = &unifi.Provider{
			ApiKey:  cfg.UnifiAPIKey,
			SiteId:  cfg.UnifiSiteId,
			BaseUrl: fmt.Sprintf("https://%s/proxy/network/integration/v1", unifiHostIP),
		}
	}

	ctx := context.Background()

	log.Printf("Syncing DNS records for %d sites...\n", len(cfg.Sites))
	var desiredRecords = []libdns.Address{
		{Name: "@", IP: netip.MustParseAddr(hostIP), TTL: defaultDNSTTL},
	}
	for _, site := range cfg.Sites {
		if site.ManageDNS != nil && !*site.ManageDNS {
			log.Printf("skipping DNS sync for %s as manage-dns is false", site.Subdomain)
			continue
		}
		// Proxied sites should point to the Caddy server (cfg.Addr), not the upstream.
		// Non-proxied sites (proxy: false) point directly to their own addr.
		var rawAddr string
		if site.Proxy == nil || *site.Proxy {
			rawAddr = cfg.Addr
		} else {
			rawAddr = site.Addr
		}
		var ip netip.Addr
		if strings.Contains(rawAddr, ":") {
			ip = netip.MustParseAddrPort(rawAddr).Addr()
		} else {
			ip = netip.MustParseAddr(rawAddr)
		}
		desiredRecords = append(desiredRecords, libdns.Address{
			Name: site.Subdomain,
			IP:   ip,
			TTL:  defaultDNSTTL,
		})
	}
	if err := syncRecords(ctx, provider, domain, desiredRecords); err != nil {
		log.Fatal(err)
	}
	if usingExampleProvider {
		records, err := provider.GetRecords(ctx, domain)
		if err != nil {
			log.Printf("warning: could not retrieve DNS records from example provider: %v", err)
		} else {
			log.Println("WARNING: DNS records were NOT automatically updated (example provider was used).")
			log.Println("You must manually set the following DNS records:")
			for _, r := range records {
				rr := r.RR()
				log.Printf("  %s %s %s", rr.Name, rr.Type, rr.Data)
			}
		}
	}
	log.Printf("Synced DNS recods")

	log.Println("All done. Run 'caddy reload' to apply the new Caddyfile.")
}

// syncRecords ensures the zone contains exactly the desired A records.
// It creates missing records and deletes any existing A records not in the desired list.
func syncRecords(ctx context.Context, provider DNSProvider, zone string, desired []libdns.Address) error {
	// Build a lookup set from desired records: "name|ip" -> Address
	type key struct {
		name string
		ip   string
	}
	desiredSet := make(map[key]bool, len(desired))
	for _, d := range desired {
		desiredSet[key{d.Name, d.IP.String()}] = true
	}

	// Fetch existing records
	existing, err := provider.GetRecords(ctx, zone)
	if err != nil {
		return fmt.Errorf("getting records: %w", err)
	}

	// Determine which existing A records to delete (not in desired set)
	var toDelete []libdns.Record
	existingSet := make(map[key]bool)
	for _, rec := range existing {
		rr := rec.RR()
		if rr.Type != "A" {
			continue
		}
		k := key{rr.Name, rr.Data}
		existingSet[k] = true
		if !desiredSet[k] {
			log.Printf("will delete: %s A %s", rr.Name, rr.Data)
			toDelete = append(toDelete, rec)
		}
	}

	// Determine which desired records to create (not already existing)
	var toCreate []libdns.Record
	for _, d := range desired {
		k := key{d.Name, d.IP.String()}
		if !existingSet[k] {
			log.Printf("will create: %s A %s", d.Name, d.IP)
			toCreate = append(toCreate, d)
		}
	}

	// Delete stale records
	if len(toDelete) > 0 {
		deleted, err := provider.DeleteRecords(ctx, zone, toDelete)
		if err != nil {
			return fmt.Errorf("deleting records: %w", err)
		}
		log.Printf("deleted %d record(s)", len(deleted))
	}

	// Create missing records
	if len(toCreate) > 0 {
		created, err := provider.AppendRecords(ctx, zone, toCreate)
		if err != nil {
			return fmt.Errorf("creating records: %w", err)
		}
		log.Printf("created %d record(s)", len(created))
	}

	if len(toDelete) == 0 && len(toCreate) == 0 {
		log.Println("zone is already in sync, nothing to do")
	}

	return nil
}
