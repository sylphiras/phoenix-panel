// Package nodes holds node logic: the Wings configuration and finding nodes
// with free capacity for automatic deployment.
package nodes

import (
	"context"
	"strings"

	"github.com/jmoiron/sqlx"

	"github.com/sylphiras/phoenix-panel/internal/api"
	"github.com/sylphiras/phoenix-panel/internal/crypto/laravel"
	"github.com/sylphiras/phoenix-panel/internal/models"
)

// Config is Node::getConfiguration, the contents of Wings' config.yml.
type Config struct {
	Debug         bool      `json:"debug" yaml:"debug"`
	UUID          string    `json:"uuid" yaml:"uuid"`
	TokenID       string    `json:"token_id" yaml:"token_id"`
	Token         string    `json:"token" yaml:"token"`
	API           APIConfig `json:"api" yaml:"api"`
	System        System    `json:"system" yaml:"system"`
	AllowedMounts []string  `json:"allowed_mounts" yaml:"allowed_mounts"`
	Remote        string    `json:"remote" yaml:"remote"`
}

// APIConfig is the api block.
type APIConfig struct {
	Host        string `json:"host" yaml:"host"`
	Port        uint16 `json:"port" yaml:"port"`
	SSL         SSL    `json:"ssl" yaml:"ssl"`
	UploadLimit uint32 `json:"upload_limit" yaml:"upload_limit"`
}

// SSL is the api.ssl block.
type SSL struct {
	Enabled bool   `json:"enabled" yaml:"enabled"`
	Cert    string `json:"cert" yaml:"cert"`
	Key     string `json:"key" yaml:"key"`
}

// System is the system block.
type System struct {
	Data string `json:"data" yaml:"data"`
	SFTP SFTP   `json:"sftp" yaml:"sftp"`
}

// SFTP is the system.sftp block.
type SFTP struct {
	BindPort uint16 `json:"bind_port" yaml:"bind_port"`
}

// Configuration builds the Wings configuration for a node.
func Configuration(ctx context.Context, db *sqlx.DB, enc *laravel.Encrypter, appURL string, n *models.Node) (*Config, error) {
	token, err := enc.DecryptString(n.DaemonToken)
	if err != nil {
		return nil, err
	}
	mounts := []string{}
	if err := db.SelectContext(ctx, &mounts, "SELECT mounts.source FROM mounts INNER JOIN mount_node ON mount_node.mount_id = mounts.id WHERE mount_node.node_id = ?", n.ID); err != nil {
		return nil, err
	}
	fqdn := strings.ToLower(n.FQDN)
	return &Config{
		UUID: n.UUID, TokenID: n.DaemonTokenID, Token: token,
		API: APIConfig{
			Host: "0.0.0.0", Port: n.DaemonListen,
			SSL: SSL{
				Enabled: !n.BehindProxy && n.Scheme == "https",
				Cert:    "/etc/letsencrypt/live/" + fqdn + "/fullchain.pem",
				Key:     "/etc/letsencrypt/live/" + fqdn + "/privkey.pem",
			},
			UploadLimit: n.UploadSize,
		},
		System:        System{Data: n.DaemonBase, SFTP: SFTP{BindPort: n.DaemonSFTP}},
		AllowedMounts: mounts,
		Remote:        strings.TrimRight(appURL, "/"),
	}, nil
}

// FindViable mirrors FindViableNodesService: public nodes in the given
// locations with room for the memory and disk (honouring overallocation).
// With page set it paginates and returns the total.
func FindViable(ctx context.Context, db *sqlx.DB, locations []int64, memory, disk int64, page *int, perPage int) ([]models.Node, int, error) {
	where := "nodes.public = 1"
	args := []any{}
	if len(locations) > 0 {
		where += " AND nodes.location_id IN (" + strings.TrimSuffix(strings.Repeat("?,", len(locations)), ",") + ")"
		for _, l := range locations {
			args = append(args, l)
		}
	}
	base := `FROM nodes LEFT JOIN servers ON servers.node_id = nodes.id WHERE ` + where + ` GROUP BY nodes.id
		HAVING (IFNULL(SUM(servers.memory), 0) + ?) <= (nodes.memory * (1 + (nodes.memory_overallocate / 100)))
		AND (IFNULL(SUM(servers.disk), 0) + ?) <= (nodes.disk * (1 + (nodes.disk_overallocate / 100)))`
	args = append(args, memory, disk)

	total := 0
	limit := ""
	if page != nil {
		if err := db.GetContext(ctx, &total, "SELECT COUNT(*) FROM (SELECT nodes.id "+base+") AS viable", args...); err != nil {
			return nil, 0, err
		}
		limit = " LIMIT ? OFFSET ?"
	}
	q := "SELECT nodes.* " + base + limit
	qargs := args
	if page != nil {
		qargs = append(append([]any{}, args...), perPage, (*page-1)*perPage)
	}
	var out []models.Node
	if err := db.SelectContext(ctx, &out, q, qargs...); err != nil {
		return nil, 0, err
	}
	if len(out) == 0 {
		return nil, 0, api.Display("NoViableNodeException", "No nodes satisfying the requirements specified for automatic deployment could be found.")
	}
	return out, total, nil
}
