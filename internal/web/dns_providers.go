package web

import (
	"context"
	"database/sql"
	"errors"
	"net/http"
	"strings"
	"time"

	"github.com/fun90/airopscat/internal/dns"
	"github.com/fun90/airopscat/internal/store"
)

func (s *Server) dnsClient(ctx context.Context, providerID int64) (*dns.Client, error) {
	tok, err := store.DNSProviderToken(ctx, s.DB, s.Field, providerID)
	if err != nil {
		return nil, err
	}
	return &dns.Client{BaseURL: s.DNSBaseURL, Token: tok}, nil
}

func (s *Server) dnsProviderList(w http.ResponseWriter, r *http.Request) {
	id, ok := modalEditID(w, r)
	if !ok {
		return
	}
	p := &store.DNSProvider{Enabled: true}
	if id != 0 {
		var err error
		p, err = store.DNSProviderByID(r.Context(), s.DB, id)
		if !s.recordFound(w, r, p != nil, err) {
			return
		}
	}
	s.dnsProviderPage(w, r, r, http.StatusOK, p, "", id != 0 || modalNew(r))
}

// dnsProviderPage 渲染服务商列表；open 时自动打开新增/编辑弹窗。Token 只显示是否已保存，从不回显。
func (s *Server) dnsProviderPage(w http.ResponseWriter, r, post *http.Request, status int, p *store.DNSProvider, msg string, open bool) {
	q := strings.TrimSpace(r.URL.Query().Get("q"))
	page, size := pageParams(r)
	list, total, err := store.DNSProviderList(r.Context(), s.DB, q, page, size)
	if err != nil {
		s.fail(w, r, err)
		return
	}
	d := s.pageData(r, "DNS 服务商", "dns")
	d["List"], d["Q"], d["Page"], d["Pages"] = list, q, page, (total+size-1)/size
	d["Form"], d["FormErr"] = p, msg
	formModalData(d, r, post, "/admin/dns-providers", open, p.ID)
	s.render(w, "dns_providers", status, d)
}

func (s *Server) dnsProviderSave(w http.ResponseWriter, r *http.Request) {
	id, ok := optionalPathID(w, r)
	if !ok {
		return
	}
	p := &store.DNSProvider{ID: id, Name: formValue(r, "name"), AccountID: formValue(r, "account_id"), Remark: formValue(r, "remark"), Enabled: r.PostFormValue("enabled") == "1"}
	_, err := store.SaveDNSProvider(r.Context(), s.DB, s.Field, p, strings.TrimSpace(r.PostFormValue("api_token")))
	if err != nil {
		msg, ok := s.saveErr(w, r, err)
		if ok {
			if p.ID != 0 {
				if cur, _ := store.DNSProviderByID(r.Context(), s.DB, p.ID); cur != nil {
					p.HasToken = cur.HasToken
				}
			}
			s.dnsProviderPage(w, modalListRequest(r, "/admin/dns-providers"), r, http.StatusUnprocessableEntity, p, msg, true)
		}
		return
	}
	redirectModalSaved(w, r, "/admin/dns-providers", "DNS 服务商已保存")
}

func (s *Server) dnsProviderTest(w http.ResponseWriter, r *http.Request) {
	id, ok := pathID(w, r, "id")
	if !ok {
		return
	}
	c, err := s.dnsClient(r.Context(), id)
	if errors.Is(err, sql.ErrNoRows) {
		http.NotFound(w, r)
		return
	}
	ctx, cancel := context.WithTimeout(r.Context(), 30*time.Second)
	defer cancel()
	if err == nil {
		err = c.Verify(ctx)
	}
	msg := "Token 验证通过"
	if err != nil {
		msg = err.Error()
	}
	if e := store.RecordDNSProviderCheck(r.Context(), s.DB, id, err == nil, msg); e != nil {
		s.fail(w, r, e)
		return
	}
	if err != nil {
		redirectMsg(w, r, "/admin/dns-providers", "err", "验证失败："+msg)
		return
	}
	redirectMsg(w, r, "/admin/dns-providers", "msg", msg)
}

func (s *Server) dnsProviderDelete(w http.ResponseWriter, r *http.Request) {
	id, ok := pathID(w, r, "id")
	if !ok {
		return
	}
	s.deleteDone(w, r, store.DeleteDNSProvider(r.Context(), s.DB, id), "/admin/dns-providers", "DNS 服务商已删除")
}
