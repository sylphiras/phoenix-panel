package main

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"net"
	"strconv"
	"strings"
	"time"

	"github.com/google/uuid"
	"github.com/jmoiron/sqlx"

	"github.com/sylphiras/phoenix-panel/internal/crypto/hash"
	"github.com/sylphiras/phoenix-panel/internal/crypto/laravel"
	"github.com/sylphiras/phoenix-panel/internal/models"
	"github.com/sylphiras/phoenix-panel/internal/nodes"
)

// Node commands the installer uses to connect a Wings daemon on the same
// server without going through the web interface.

// nodeInput holds node:make's values after prompting.
type nodeInput struct {
	name, location, fqdn, scheme, daemonBase string
	behindProxy, public                      bool
	memory, disk, uploadSize                 int64
	listen, sftp                             int64
}

func (in nodeInput) validate() error {
	if in.name == "" || len(in.name) > 100 {
		return errors.New("the node name must be 1 to 100 characters")
	}
	if in.fqdn == "" {
		return errors.New("the FQDN is required")
	}
	if in.scheme != "http" && in.scheme != "https" {
		return errors.New("the scheme must be http or https")
	}
	// Pterodactyl refuses an IP address with https: no certificate covers it.
	if in.scheme == "https" && !in.behindProxy && net.ParseIP(in.fqdn) != nil {
		return errors.New("an IP address cannot be used with https; use a domain name or http")
	}
	if in.memory < 0 || in.disk < 0 {
		return errors.New("memory and disk must be 0 or more")
	}
	for _, p := range []int64{in.listen, in.sftp} {
		if p < 1 || p > 65535 {
			return fmt.Errorf("port %d is out of range", p)
		}
	}
	if in.listen == in.sftp {
		return errors.New("the daemon and SFTP ports must differ")
	}
	if in.uploadSize < 1 || in.uploadSize > 1024 {
		return errors.New("the upload size must be between 1 and 1024 MiB")
	}
	if in.daemonBase == "" || !strings.HasPrefix(in.daemonBase, "/") {
		return errors.New("the data directory must be an absolute path")
	}
	return nil
}

// findLocation finds a location by short code or ID.
func findLocation(ctx context.Context, db *sqlx.DB, ref string) (*models.Location, error) {
	var loc models.Location
	err := db.GetContext(ctx, &loc, "SELECT * FROM locations WHERE short = ? OR CAST(id AS CHAR) = ? ORDER BY short = ? DESC LIMIT 1", ref, ref, ref)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, fmt.Errorf("no location matches %q (create it with location:make)", ref)
	}
	return &loc, err
}

// findNode finds a node by ID or UUID.
func findNode(ctx context.Context, db *sqlx.DB, ref string) (*models.Node, error) {
	var n models.Node
	err := db.GetContext(ctx, &n, "SELECT * FROM nodes WHERE uuid = ? OR CAST(id AS CHAR) = ? LIMIT 1", ref, ref)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, fmt.Errorf("no node matches %q", ref)
	}
	return &n, err
}

// createNode inserts a node with a new daemon token, like the admin area.
func createNode(ctx context.Context, db *sqlx.DB, enc *laravel.Encrypter, locationID uint32, in nodeInput) (*models.Node, error) {
	token, err := enc.EncryptString(hash.RandomString(64))
	if err != nil {
		return nil, err
	}
	now := time.Now()
	res, err := db.ExecContext(ctx, "INSERT INTO nodes (uuid, public, name, location_id, fqdn, scheme, behind_proxy, maintenance_mode, memory, memory_overallocate, disk, disk_overallocate, upload_size, daemon_token_id, daemon_token, daemonListen, daemonSFTP, daemonBase, created_at, updated_at) VALUES (?, ?, ?, ?, ?, ?, ?, 0, ?, 0, ?, 0, ?, ?, ?, ?, ?, ?, ?, ?)",
		uuid.NewString(), in.public, in.name, locationID, in.fqdn, in.scheme, in.behindProxy, in.memory, in.disk, in.uploadSize,
		hash.RandomString(16), token, in.listen, in.sftp, in.daemonBase, now, now)
	if err != nil {
		return nil, err
	}
	id, _ := res.LastInsertId()
	var n models.Node
	if err := db.GetContext(ctx, &n, "SELECT * FROM nodes WHERE id = ?", id); err != nil {
		return nil, err
	}
	return &n, nil
}

func nodeMake(ctx context.Context, g *globals, args []string) error {
	fs := newFlags("node:make")
	name := fs.String("name", "", "node name")
	location := fs.String("location", "", "location short code or ID")
	fqdn := fs.String("fqdn", "", "domain name (or IP address with http) browsers use to reach Wings")
	scheme := fs.String("scheme", "", "http or https (default https unless the FQDN is an IP address)")
	behindProxy := fs.Bool("behind-proxy", false, "Wings is behind a proxy that terminates TLS")
	public := fs.Bool("public", true, "allow automatic deployment to this node")
	memory := fs.Int64("memory", -1, "total memory in MiB")
	disk := fs.Int64("disk", -1, "total disk space in MiB")
	upload := fs.Int64("upload-size", 100, "maximum web upload size in MiB")
	listen := fs.Int64("daemon-listen", 8080, "Wings API port")
	sftp := fs.Int64("daemon-sftp", 2022, "Wings SFTP port")
	base := fs.String("daemon-base", "/var/lib/pterodactyl/volumes", "where Wings stores server files")
	printID := fs.Bool("print-id", false, "print only the new node's ID")
	noInteraction := fs.Bool("no-interaction", false, "never prompt")
	if err := fs.Parse(args); err != nil {
		return err
	}
	cfg, db, err := openDB(ctx, g)
	if err != nil {
		return err
	}
	defer db.Close()
	enc, err := laravel.New(cfg.AppKey)
	if err != nil {
		return err
	}
	p := newPrompter(*noInteraction)
	in := nodeInput{public: *public, behindProxy: *behindProxy, uploadSize: *upload, listen: *listen, sftp: *sftp, daemonBase: *base}
	if in.name, err = p.ask("Node name", *name, ""); err != nil {
		return err
	}
	if in.location, err = p.ask("Location short code or ID", *location, ""); err != nil {
		return err
	}
	if in.fqdn, err = p.ask("FQDN", *fqdn, ""); err != nil {
		return err
	}
	in.fqdn = strings.ToLower(strings.TrimSpace(in.fqdn))
	defScheme := "https"
	if net.ParseIP(in.fqdn) != nil {
		defScheme = "http"
	}
	if in.scheme, err = p.ask("Scheme (http or https)", *scheme, defScheme); err != nil {
		return err
	}
	askInt := func(q string, v int64) (int64, error) {
		if v >= 0 {
			return v, nil
		}
		s, err := p.ask(q, "", "")
		if err != nil {
			return 0, err
		}
		return strconv.ParseInt(s, 10, 64)
	}
	if in.memory, err = askInt("Total memory (MiB)", *memory); err != nil {
		return err
	}
	if in.disk, err = askInt("Total disk space (MiB)", *disk); err != nil {
		return err
	}
	if err := in.validate(); err != nil {
		return err
	}
	loc, err := findLocation(ctx, db, in.location)
	if err != nil {
		return err
	}
	n, err := createNode(ctx, db, enc, loc.ID, in)
	if err != nil {
		return err
	}
	if *printID {
		fmt.Println(n.ID)
	} else {
		fmt.Printf("Created node %s (ID %d, UUID %s).\n", n.Name, n.ID, n.UUID)
	}
	return nil
}

func nodeDelete(ctx context.Context, g *globals, args []string) error {
	fs := newFlags("node:delete")
	noInteraction := fs.Bool("no-interaction", false, "never prompt")
	if err := fs.Parse(args); err != nil {
		return err
	}
	if fs.NArg() != 1 {
		return errors.New("usage: phoenix node:delete [--no-interaction] <node id or uuid>")
	}
	_, db, err := openDB(ctx, g)
	if err != nil {
		return err
	}
	defer db.Close()
	n, err := findNode(ctx, db, fs.Arg(0))
	if err != nil {
		return err
	}
	var count int
	if err := db.GetContext(ctx, &count, "SELECT COUNT(id) FROM servers WHERE node_id = ?", n.ID); err != nil {
		return err
	}
	if count > 0 {
		return fmt.Errorf("node %s still has %d server(s); delete or transfer them first", n.Name, count)
	}
	if !newPrompter(*noInteraction).confirm(fmt.Sprintf("Delete node %s (ID %d)?", n.Name, n.ID), *noInteraction) {
		return errors.New("cancelled")
	}
	tx, err := db.BeginTxx(ctx, nil)
	if err != nil {
		return err
	}
	defer tx.Rollback() //nolint:errcheck
	for _, q := range []string{"DELETE FROM allocations WHERE node_id = ?", "DELETE FROM mount_node WHERE node_id = ?", "DELETE FROM nodes WHERE id = ?"} {
		if _, err := tx.ExecContext(ctx, q, n.ID); err != nil {
			return err
		}
	}
	if err := tx.Commit(); err != nil {
		return err
	}
	fmt.Println("Node deleted.")
	return nil
}

func allocationMake(ctx context.Context, g *globals, args []string) error {
	fs := newFlags("allocation:make")
	node := fs.String("node", "", "node ID or UUID")
	ip := fs.String("ip", "", "IP address, hostname or CIDR block (/25 to /32)")
	ports := fs.String("ports", "", "comma-separated ports or ranges, e.g. 25565,25570-25580")
	alias := fs.String("alias", "", "IP alias shown to users (optional)")
	noInteraction := fs.Bool("no-interaction", false, "never prompt")
	if err := fs.Parse(args); err != nil {
		return err
	}
	_, db, err := openDB(ctx, g)
	if err != nil {
		return err
	}
	defer db.Close()
	p := newPrompter(*noInteraction)
	ref, err := p.ask("Node ID or UUID", *node, "")
	if err != nil {
		return err
	}
	n, err := findNode(ctx, db, ref)
	if err != nil {
		return err
	}
	addr, err := p.ask("IP address", *ip, "")
	if err != nil {
		return err
	}
	list, err := p.ask("Ports", *ports, "")
	if err != nil {
		return err
	}
	var portList []string
	for _, s := range strings.Split(list, ",") {
		if s = strings.TrimSpace(s); s != "" {
			portList = append(portList, s)
		}
	}
	if len(portList) == 0 {
		return errors.New("no ports given")
	}
	var a *string
	if *alias != "" {
		a = alias
	}
	if err := nodes.AssignAllocations(ctx, db, n.ID, addr, portList, a); err != nil {
		return err
	}
	var count int
	_ = db.GetContext(ctx, &count, "SELECT COUNT(*) FROM allocations WHERE node_id = ?", n.ID)
	fmt.Printf("Node %s now has %d allocation(s).\n", n.Name, count)
	return nil
}
