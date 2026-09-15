package audit

import (
	"log"
	"nginx_web_ui/internal/store"
	"time"
)

type Entry struct {
	Time    time.Time `json:"time"`
	User    string    `json:"user"`
	IP      string    `json:"ip"`
	Action  string    `json:"action"`
	Target  string    `json:"target"`
	Success bool      `json:"success"`
	Error   string    `json:"error"`
}
type Service struct{ Rows *store.Store[Entry] }

func (s *Service) Record(e Entry) {
	e.Time = time.Now()
	if err := s.Rows.Update(func(rows []Entry) ([]Entry, error) { return append(rows, e), nil }); err != nil {
		log.Printf("审计日志写入失败 action=%s: %v", e.Action, err)
	}
}

type Page struct {
	Items    []Entry `json:"items"`
	Total    int     `json:"total"`
	Page     int     `json:"page"`
	PageSize int     `json:"page_size"`
}

func (s *Service) List(page, size int) (Page, error) {
	rows, e := s.Rows.Load()
	if e != nil {
		return Page{}, e
	}
	if page < 1 {
		page = 1
	}
	if size < 1 {
		size = 20
	}
	if size > 100 {
		size = 100
	}
	out := Page{Items: []Entry{}, Total: len(rows), Page: page, PageSize: size}
	if page > (len(rows)+size-1)/size {
		return out, nil
	}
	start := len(rows) - (page-1)*size - 1
	for i := start; i >= 0 && len(out.Items) < size; i-- {
		out.Items = append(out.Items, rows[i])
	}
	return out, nil
}
