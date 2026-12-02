package store

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"strconv"
	"strings"
	"time"

	"github.com/fun90/airopscat/internal/crypto"
)

// ErrConflict 表示违反唯一约束或仍被引用，调用方应提示用户而不是报 500。
var ErrConflict = errors.New("冲突")

type Server struct {
	ID                 int64
	Name               string
	IP                 string
	SSHPort            int
	AuthType           string
	Username           string
	HasAuth            bool // 是否已保存凭据；明文不回传页面
	Region             string
	ServerType         int
	ExpireDate         string
	BandwidthDay       string // 每月流量重置日 1-31，空为未设置；超过当月天数按月末
	Supplier           string
	SupplierURL        string
	Price              *int64 // 分，对应 PriceMonths 个月
	PriceMonths        int    // 1 月付，12 年付
	Multiple           float64
	Bandwidth          *int
	BandwidthUnit      string // 月流量额度单位：GB（1000³）或 GiB（1024³）
	CPUCores           *int
	Disabled           bool
	External           bool
	Remark             string
	Failover           int   // 已手动切走的部署位数：DNS 自动切到同节点其他部署位
	Placements         int   // 列表用：部署位数量
	Unreachable        int   // 列表用：国内探测判定不可达的代理部署位数
	LandingUnreachable int   // 列表用：代理服务器探测判定不可达的落地部署位数
	UsedBytes          int64 // 列表用：当前流量周期 vnstat 已用（上+下）
	HasUsage           bool  // 列表用：当前周期是否有 vnstat 数据
}

const serverCols = `id, coalesce(name,''), ip, coalesce(ssh_port,22), coalesce(auth_type,'PASSWORD'), coalesce(username,''),
	coalesce(auth,'') <> '', coalesce(region,''), coalesce(server_type,0), coalesce(expire_date,''),
	coalesce(cast(cast(strftime('%d',bandwidth_date) AS INTEGER) AS TEXT),''), coalesce(supplier,''), coalesce(supplier_url,''), price, price_months, coalesce(multiple,1), bandwidth, bandwidth_unit, cpu_cores,
	disabled, external_server, coalesce(remark,''), (SELECT count(*) FROM node_server f WHERE f.server_id = server.id AND f.failover = 1)`

func scanServer(row interface{ Scan(...any) error }) (*Server, error) {
	var s Server
	var price, bw, cpu sql.NullInt64
	if err := row.Scan(&s.ID, &s.Name, &s.IP, &s.SSHPort, &s.AuthType, &s.Username, &s.HasAuth, &s.Region,
		&s.ServerType, &s.ExpireDate, &s.BandwidthDay, &s.Supplier, &s.SupplierURL, &price, &s.PriceMonths, &s.Multiple, &bw, &s.BandwidthUnit, &cpu,
		&s.Disabled, &s.External, &s.Remark, &s.Failover); err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			return nil, nil
		}
		return nil, err
	}
	if price.Valid {
		s.Price = &price.Int64
	}
	if bw.Valid {
		v := int(bw.Int64)
		s.Bandwidth = &v
	}
	if cpu.Valid {
		v := int(cpu.Int64)
		s.CPUCores = &v
	}
	return &s, nil
}

// serverLatestVnstat 是 latestVnstatSQL 改写到未起别名的 server 表上的版本。
var serverLatestVnstat = strings.NewReplacer("s.id", "server.id", "s.bandwidth_date", "server.bandwidth_date").Replace(latestVnstatSQL)

// ServerList 分页查询服务器，search 匹配名称、IP、域名、供应商、备注。
func ServerList(ctx context.Context, db *sql.DB, search, filter, sort string, asc bool, now time.Time, page, size int) ([]*Server, int, error) {
	where, args := "1=1", []any{}
	if search != "" {
		where = `(name LIKE ? OR ip LIKE ? OR supplier LIKE ? OR remark LIKE ?)`
		for range 4 {
			args = append(args, "%"+search+"%")
		}
	}
	switch filter {
	case "external":
		where += ` AND disabled=0 AND external_server=1`
	case "expiring":
		local := now.In(Shanghai)
		where += ` AND disabled=0 AND external_server=0 AND substr(expire_date,1,10)>=? AND substr(expire_date,1,10)<=?`
		args = append(args, local.Format("2006-01-02"), local.AddDate(0, 0, 7).Format("2006-01-02"))
	case "abnormal":
		where += ` AND disabled=0 AND EXISTS (SELECT 1 FROM node_server ns WHERE ns.server_id = server.id AND (ns.failover = 1 OR ns.id IN (` + unreachableSQL + `)))`
		args = append(args, ProbeFailRounds)
	}
	dir := "DESC"
	if asc {
		dir = "ASC"
	}
	order := "id DESC"
	switch sort {
	case "expire":
		order = "(expire_date IS NULL OR expire_date='') ASC, expire_date " + dir + ", id DESC"
	case "placements":
		order = "(SELECT count(*) FROM node_server ns WHERE ns.server_id = server.id) " + dir + ", id DESC"
	}
	var total int
	if err := db.QueryRowContext(ctx, "SELECT count(*) FROM server WHERE "+where, args...).Scan(&total); err != nil {
		return nil, 0, err
	}
	queryArgs := append([]any{ProbeFailRounds, ProbeFailRounds}, vnstatPeriodArgs(now)...)
	queryArgs = append(queryArgs, args...)
	queryArgs = append(queryArgs, size, (page-1)*size)
	rows, err := db.QueryContext(ctx, `SELECT `+serverCols+`, (SELECT count(*) FROM node_server ns WHERE ns.server_id = server.id),
		(SELECT count(*) FROM node_server ns JOIN node n ON n.id = ns.node_id WHERE ns.server_id = server.id AND coalesce(n.type,0) <> 1 AND ns.id IN (`+unreachableSQL+`)),
		(SELECT count(*) FROM node_server ns JOIN node n ON n.id = ns.node_id WHERE ns.server_id = server.id AND n.type = 1 AND ns.id IN (`+unreachableSQL+`)),
		(SELECT coalesce(v.rx_bytes,0)+coalesce(v.tx_bytes,0) FROM server_metrics v WHERE v.id=`+serverLatestVnstat+`)
		FROM server WHERE `+where+` ORDER BY `+order+` LIMIT ? OFFSET ?`, queryArgs...)
	if err != nil {
		return nil, 0, err
	}
	defer rows.Close()
	var list []*Server
	for rows.Next() {
		var s Server
		var price, bw, cpu, used sql.NullInt64
		if err := rows.Scan(&s.ID, &s.Name, &s.IP, &s.SSHPort, &s.AuthType, &s.Username, &s.HasAuth, &s.Region,
			&s.ServerType, &s.ExpireDate, &s.BandwidthDay, &s.Supplier, &s.SupplierURL, &price, &s.PriceMonths, &s.Multiple, &bw, &s.BandwidthUnit, &cpu,
			&s.Disabled, &s.External, &s.Remark, &s.Failover, &s.Placements, &s.Unreachable, &s.LandingUnreachable, &used); err != nil {
			return nil, 0, err
		}
		if bw.Valid {
			v := int(bw.Int64)
			s.Bandwidth = &v
		}
		if used.Valid {
			s.UsedBytes, s.HasUsage = used.Int64, true
		}
		list = append(list, &s)
	}
	return list, total, rows.Err()
}

func ServerByID(ctx context.Context, db *sql.DB, id int64) (*Server, error) {
	return scanServer(db.QueryRowContext(ctx, `SELECT `+serverCols+` FROM server WHERE id = ?`, id))
}

func SetServerFailover(ctx context.Context, db *sql.DB, id int64, on bool) error {
	var exists bool
	if err := db.QueryRowContext(ctx, `SELECT EXISTS (SELECT 1 FROM server WHERE id = ?)`, id).Scan(&exists); err != nil {
		return err
	}
	if !exists {
		return sql.ErrNoRows
	}
	// 切走只标记有域名的部署位；恢复则清除该服务器全部部署位的标记。
	q := `UPDATE node_server SET failover = 0, failover_target = NULL WHERE server_id = ?`
	if on {
		q = `UPDATE node_server SET failover = 1, failover_target = NULL WHERE server_id = ? AND ` + placementHasDomainSQL("node_server")
	}
	_, err := db.ExecContext(ctx, q, id)
	return err
}

func nz(s string) any {
	if s == "" {
		return nil
	}
	return s
}

// bandwidthDate 把重置日存进 bandwidth_date：下游只读其中的日，取有 31 天的 2000-01 承载。
func bandwidthDate(day string) any {
	if day == "" {
		return nil
	}
	d, _ := strconv.Atoi(day) // 表单已校验 1-31
	return fmt.Sprintf("2000-01-%02d 00:00:00", d)
}

// SaveServer 新建（ID=0）或更新服务器。auth 为空表示不修改已保存的凭据。
func SaveServer(ctx context.Context, db *sql.DB, c *crypto.Cipher, s *Server, auth string) (int64, error) {
	var encAuth string
	if auth != "" {
		var err error
		if encAuth, err = c.Encrypt(auth); err != nil {
			return 0, err
		}
	}
	now := FormatTime(nowFunc())
	if s.ID == 0 {
		res, err := db.ExecContext(ctx, `INSERT INTO server (name, ip, ssh_port, auth_type, username, auth, region, server_type,
			expire_date, bandwidth_date, supplier, supplier_url, price, price_months, multiple, bandwidth, bandwidth_unit, cpu_cores, disabled, external_server, remark,
			create_time, update_time) VALUES (?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?)`,
			nz(s.Name), s.IP, s.SSHPort, s.AuthType, nz(s.Username), nz(encAuth), nz(s.Region), s.ServerType,
			nz(s.ExpireDate), bandwidthDate(s.BandwidthDay), nz(s.Supplier), nz(s.SupplierURL), s.Price, s.PriceMonths, s.Multiple, s.Bandwidth, BandwidthUnitOrDefault(s.BandwidthUnit), s.CPUCores,
			s.Disabled, s.External, nz(s.Remark), now, now)
		if err != nil {
			return 0, err
		}
		return res.LastInsertId()
	}
	tx, err := db.BeginTx(ctx, nil)
	if err != nil {
		return 0, err
	}
	defer tx.Rollback()
	var oldIP string
	if err := tx.QueryRowContext(ctx, `SELECT ip FROM server WHERE id = ?`, s.ID).Scan(&oldIP); err != nil {
		return 0, err
	}
	if s.ServerType == NodeLanding {
		// 部署位不再自动同步：服务器改为落地前，上面的代理节点部署位须先手动删除
		rows, err := tx.QueryContext(ctx, `SELECT n.name FROM node_server ns JOIN node n ON n.id = ns.node_id
			WHERE ns.server_id = ? AND ns.deployed <> 2 AND coalesce(n.type,0) <> ? ORDER BY n.id`, s.ID, NodeLanding)
		if err != nil {
			return 0, err
		}
		var names []string
		for rows.Next() {
			var name string
			if err := rows.Scan(&name); err != nil {
				rows.Close()
				return 0, err
			}
			names = append(names, name)
		}
		rows.Close()
		if err := rows.Err(); err != nil {
			return 0, err
		}
		if len(names) > 0 {
			return 0, invalid("服务器上还有代理节点的部署位，不能改为落地服务器，请先在节点中删除：%s", strings.Join(names, "、"))
		}
	}
	if err := execOne(tx.ExecContext(ctx, `UPDATE server SET name=?, ip=?, ssh_port=?, auth_type=?, username=?, auth=coalesce(?, auth), region=?,
		server_type=?, expire_date=?, bandwidth_date=?, supplier=?, supplier_url=?, price=?, price_months=?, multiple=?, bandwidth=?, bandwidth_unit=?, cpu_cores=?, disabled=?,
		external_server=?, remark=?, update_time=? WHERE id=?`,
		nz(s.Name), s.IP, s.SSHPort, s.AuthType, nz(s.Username), nz(encAuth), nz(s.Region), s.ServerType,
		nz(s.ExpireDate), bandwidthDate(s.BandwidthDay), nz(s.Supplier), nz(s.SupplierURL), s.Price, s.PriceMonths, s.Multiple, s.Bandwidth, BandwidthUnitOrDefault(s.BandwidthUnit), s.CPUCores,
		s.Disabled, s.External, nz(s.Remark), now, s.ID)); err != nil {
		return 0, err
	}
	if s.Disabled {
		if err := cleanupDisabledPlacements(ctx, tx, s.ID); err != nil {
			return 0, err
		}
	}
	if oldIP != s.IP {
		if err := retargetServerIP(ctx, tx, oldIP, s.IP, now); err != nil {
			return 0, err
		}
		// 代理节点出站地址取落地节点生效部署位的服务器 IP
		if err := markServerLandingsReferencing(ctx, tx, s.ID); err != nil {
			return 0, err
		}
	}
	if err := tx.Commit(); err != nil {
		return 0, err
	}
	if s.Disabled {
		BumpIntroVersion()
	}
	return s.ID, nil
}

// retargetServerIP 把指向原 IP 的 A 记录（含自动切换的回切目标）改为新 IP，推送 DNS 后生效。
func retargetServerIP(ctx context.Context, tx dbtx, oldIP, newIP, now string) error {
	const match = `upper(r.type) = 'A' AND r.status <> 'PENDING_DELETE' AND (r.content = ? OR r.failover_home_content = ?)`
	var busy string
	err := tx.QueryRowContext(ctx, `SELECT coalesce(r.full_name, r.name) FROM domain_dns_record r JOIN dns_auto_operation o ON o.record_id = r.id WHERE `+match+` LIMIT 1`, oldIP, oldIP).Scan(&busy)
	if err == nil {
		return invalid("域名 %s 的 DNS 自动切换尚未完成，请稍后再修改 IP", busy)
	} else if !errors.Is(err, sql.ErrNoRows) {
		return err
	}
	if _, err := tx.ExecContext(ctx, `UPDATE domain_dns_record SET content = ?, update_time = ?,
		status = CASE WHEN status IN ('SYNCED', 'SYNC_FAILED') THEN 'PENDING_UPDATE' ELSE status END
		WHERE upper(type) = 'A' AND status <> 'PENDING_DELETE' AND content = ?`, newIP, now, oldIP); err != nil {
		return err
	}
	// 回切目标只在本地使用，不涉及远端解析，无需改同步状态
	_, err = tx.ExecContext(ctx, `UPDATE domain_dns_record SET failover_home_content = ?, update_time = ? WHERE upper(type) = 'A' AND status <> 'PENDING_DELETE' AND failover_home_content = ?`, newIP, now, oldIP)
	return err
}

// DeleteServer 删除服务器：存在已部署的部署位时拒绝；其余部署位（待部署/待删除）随服务器一起删除。
func DeleteServer(ctx context.Context, db *sql.DB, id int64) error {
	err := inTx(ctx, db, func(tx *sql.Tx) error {
		var deployed int
		if err := tx.QueryRowContext(ctx, `SELECT count(*) FROM node_server ns WHERE ns.server_id = ? AND (ns.deployed IN (1, 2) OR EXISTS (SELECT 1 FROM node_deployment d WHERE d.node_server_id = ns.id))`, id).Scan(&deployed); err != nil {
			return err
		}
		if deployed > 0 {
			return fmt.Errorf("%w：服务器上还有 %d 个部署过的节点，需先在节点上移除并完成部署", ErrConflict, deployed)
		}
		if _, err := tx.ExecContext(ctx, `DELETE FROM node_server WHERE server_id = ?`, id); err != nil {
			return err
		}
		if _, err := tx.ExecContext(ctx, `DELETE FROM server WHERE id = ?`, id); err != nil {
			return err
		}
		return nil
	})
	if err == nil {
		BumpIntroVersion()
	}
	return err
}
