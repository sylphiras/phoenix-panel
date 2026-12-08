package nodes

import (
	"context"
	"encoding/binary"
	"fmt"
	"net"
	"regexp"
	"strconv"
	"strings"

	"github.com/jmoiron/sqlx"

	"github.com/sylphiras/phoenix-panel/internal/api"
)

var portRangeRe = regexp.MustCompile(`^(\d{4,5})-(\d{4,5})$`)

func isDigits(s string) bool {
	if s == "" {
		return false
	}
	for _, c := range s {
		if c < '0' || c > '9' {
			return false
		}
	}
	return true
}

// AssignAllocations mirrors AssignmentService: ip may be an address, a
// hostname or a CIDR block (/25 to /32); ports are single ports or ranges
// like "25565-25570".
func AssignAllocations(ctx context.Context, db *sqlx.DB, nodeID uint32, ip string, ports []string, alias *string) error {
	host, mask, hasMask := strings.Cut(ip, "/")
	if hasMask {
		bits, err := strconv.Atoi(mask)
		if !isDigits(mask) || err != nil || bits > 32 || bits < 25 {
			return api.Display("CidrOutOfRangeException", "CIDR notation only allows masks between /25 and /32.")
		}
	}
	// gethostbyname() returns its input unchanged when resolution fails.
	underlying := host
	if net.ParseIP(host) == nil {
		if addrs, err := net.DefaultResolver.LookupIP(ctx, "ip4", host); err == nil && len(addrs) > 0 {
			underlying = addrs[0].String()
		}
	}
	if hasMask {
		underlying += "/" + mask
	}
	ips, err := expand(underlying)
	if err != nil {
		return api.Display("DisplayException", fmt.Sprintf("Could not parse provided allocation IP address (%s): %s", underlying, err.Error()))
	}

	tx, err := db.BeginTxx(ctx, nil)
	if err != nil {
		return err
	}
	defer tx.Rollback() //nolint:errcheck
	for _, addr := range ips {
		for _, port := range ports {
			if !isDigits(port) && !portRangeRe.MatchString(port) {
				return api.Display("InvalidPortMappingException", fmt.Sprintf("The mapping provided for %s was invalid and could not be processed.", port))
			}
			var list []int
			if m := portRangeRe.FindStringSubmatch(port); m != nil {
				lo, _ := strconv.Atoi(m[1])
				hi, _ := strconv.Atoi(m[2])
				count := hi - lo + 1
				if lo > hi {
					count = lo - hi + 1 // PHP range() also counts down
				}
				if count > 1000 {
					return api.Display("TooManyPortsInRangeException", "Adding more than 1000 ports in a single range at once is not supported.")
				}
				if lo <= 1024 || hi > 65535 {
					return api.Display("PortOutOfRangeException", "Ports in an allocation must be greater than 1024 and less than or equal to 65535.")
				}
				if lo <= hi {
					for p := lo; p <= hi; p++ {
						list = append(list, p)
					}
				} else {
					for p := lo; p >= hi; p-- {
						list = append(list, p)
					}
				}
			} else {
				p, _ := strconv.Atoi(port)
				if p <= 1024 || p > 65535 {
					return api.Display("PortOutOfRangeException", "Ports in an allocation must be greater than 1024 and less than or equal to 65535.")
				}
				list = []int{p}
			}
			if len(list) == 0 {
				continue
			}
			vals := make([]string, 0, len(list))
			args := make([]any, 0, len(list)*5)
			for _, p := range list {
				vals = append(vals, "(?, ?, ?, ?, ?)")
				args = append(args, alias, addr, nodeID, p, nil)
			}
			if _, err := tx.ExecContext(ctx, "INSERT IGNORE INTO allocations (ip_alias, ip, node_id, port, server_id) VALUES "+strings.Join(vals, ", "), args...); err != nil {
				return err
			}
		}
	}
	return tx.Commit()
}

// expand returns every address of an IP or IPv4 CIDR block.
func expand(s string) ([]string, error) {
	if !strings.Contains(s, "/") {
		ip := net.ParseIP(s)
		if ip == nil {
			return nil, fmt.Errorf("Invalid IP address format")
		}
		return []string{ip.String()}, nil
	}
	ip, n, err := net.ParseCIDR(s)
	if err != nil || ip.To4() == nil {
		return nil, fmt.Errorf("Invalid IP address format")
	}
	start := binary.BigEndian.Uint32(n.IP.To4())
	ones, _ := n.Mask.Size()
	size := uint32(1) << (32 - ones)
	out := make([]string, 0, size)
	for i := uint32(0); i < size; i++ {
		b := make(net.IP, 4)
		binary.BigEndian.PutUint32(b, start+i)
		out = append(out, b.String())
	}
	return out, nil
}
