package auth

import (
	"crypto/rand"
	"encoding/hex"
	"errors"
	"fmt"
	"golang.org/x/crypto/bcrypt"
	"nginx_web_ui/internal/store"
	"regexp"
	"sync"
	"time"
)

var ErrUnauthorized = errors.New("登录已失效，请重新登录")
var ErrCredentials = errors.New("用户名或密码错误")

type User struct {
	ID           string    `json:"id"`
	Username     string    `json:"username"`
	PasswordHash string    `json:"password_hash"`
	CreatedAt    time.Time `json:"created_at"`
}
type PublicUser struct {
	CanCreateUsers bool      `json:"can_create_users"`
	CanManage      bool      `json:"can_manage"`
	ID             string    `json:"id"`
	Username       string    `json:"username"`
	CreatedAt      time.Time `json:"created_at"`
}

func (u User) Public() PublicUser {
	return PublicUser{ID: u.ID, Username: u.Username, CreatedAt: u.CreatedAt}
}

type session struct {
	UserID  string
	Expires time.Time
}
type Service struct {
	mu       sync.Mutex
	users    *store.Store[User]
	sessions map[string]session
	ttl      time.Duration
	now      func() time.Time
}

func New(s *store.Store[User], ttl time.Duration) *Service {
	return &Service{users: s, sessions: map[string]session{}, ttl: ttl, now: time.Now}
}
func ID(prefix string) (string, error) {
	b := make([]byte, 32)
	if _, e := rand.Read(b); e != nil {
		return "", e
	}
	return prefix + hex.EncodeToString(b), nil
}
func passwordHash(password string) (string, error) {
	if len(password) < 10 || len(password) > 72 {
		return "", errors.New("密码长度应为 10–72 字节")
	}
	b, e := bcrypt.GenerateFromPassword([]byte(password), bcrypt.DefaultCost)
	return string(b), e
}

var usernamePattern = regexp.MustCompile(`^[a-zA-Z0-9_.-]{3,64}$`)

func (s *Service) List() ([]PublicUser, error) {
	users, e := s.users.Load()
	out := make([]PublicUser, 0, len(users))
	for _, u := range users {
		out = append(out, u.Public())
	}
	return out, e
}
func (s *Service) Create(username, password string, initialize bool) (PublicUser, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if !usernamePattern.MatchString(username) {
		return PublicUser{}, errors.New("用户名须为 3–64 位字母、数字、点、下划线或短横线")
	}
	hash, e := passwordHash(password)
	if e != nil {
		return PublicUser{}, e
	}
	id, e := ID("user_")
	if e != nil {
		return PublicUser{}, e
	}
	u := User{id, username, hash, s.now()}
	e = s.users.Update(func(users []User) ([]User, error) {
		if initialize && len(users) > 0 {
			return nil, errors.New("系统已经初始化")
		}
		if !initialize && len(users) == 0 {
			return nil, errors.New("请先初始化")
		}
		for _, old := range users {
			if old.Username == username {
				return nil, errors.New("用户名已存在")
			}
		}
		return append(users, u), nil
	})
	return u.Public(), e
}
func (s *Service) Login(username, password string) (string, PublicUser, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	users, e := s.users.Load()
	if e != nil {
		return "", PublicUser{}, e
	}
	for _, u := range users {
		if u.Username == username && bcrypt.CompareHashAndPassword([]byte(u.PasswordHash), []byte(password)) == nil {
			token, e := ID("")
			if e != nil {
				return "", PublicUser{}, e
			}
			for k, v := range s.sessions {
				if !s.now().Before(v.Expires) {
					delete(s.sessions, k)
				}
			}
			if len(s.sessions) >= 10000 {
				return "", PublicUser{}, errors.New("会话数量已达上限")
			}
			s.sessions[token] = session{u.ID, s.now().Add(s.ttl)}
			return token, u.Public(), nil
		}
	}
	return "", PublicUser{}, ErrCredentials
}
func (s *Service) Resolve(token string) (PublicUser, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	v, ok := s.sessions[token]
	if !ok || !s.now().Before(v.Expires) {
		delete(s.sessions, token)
		return PublicUser{}, ErrUnauthorized
	}
	users, e := s.users.Load()
	if e != nil {
		return PublicUser{}, e
	}
	for _, u := range users {
		if u.ID == v.UserID {
			return u.Public(), nil
		}
	}
	delete(s.sessions, token)
	return PublicUser{}, ErrUnauthorized
}
func (s *Service) Logout(token string) { s.mu.Lock(); defer s.mu.Unlock(); delete(s.sessions, token) }
func (s *Service) invalidate(id string) {
	for k, v := range s.sessions {
		if v.UserID == id {
			delete(s.sessions, k)
		}
	}
}
func (s *Service) Delete(id string) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	e := s.users.Update(func(users []User) ([]User, error) {
		for i, u := range users {
			if u.ID == id {
				if len(users) == 1 {
					return nil, errors.New("不能删除最后一个用户")
				}
				return append(users[:i], users[i+1:]...), nil
			}
		}
		return nil, errors.New("用户不存在")
	})
	if e == nil {
		s.invalidate(id)
	}
	return e
}
func (s *Service) ChangePassword(id, old, password string, self bool) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	hash, e := passwordHash(password)
	if e != nil {
		return e
	}
	e = s.users.Update(func(users []User) ([]User, error) {
		for i, u := range users {
			if u.ID == id {
				if self && bcrypt.CompareHashAndPassword([]byte(u.PasswordHash), []byte(old)) != nil {
					return nil, fmt.Errorf("原密码错误")
				}
				users[i].PasswordHash = hash
				return users, nil
			}
		}
		return nil, errors.New("用户不存在")
	})
	if e == nil {
		s.invalidate(id)
	}
	return e
}
