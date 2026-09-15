package api

import (
	"encoding/json"
	"net/http"
	"testing"
)

func TestConfiguredAdminCanCreateUsers(t *testing.T) {
	a, r := testApp(t)
	a.Config.UserAdmin = "owner_test"
	owner, err := a.Auth.Create("owner_test", "password123", true)
	if err != nil {
		t.Fatal(err)
	}
	for _, name := range []string{"admin", "Owner_test"} {
		if _, err := a.Auth.Create(name, "password123", false); err != nil {
			t.Fatal(err)
		}
	}
	login := func(name string) *http.Cookie {
		w := request(t, r, "POST", "/api/auth/login", map[string]string{"username": name, "password": "password123"}, nil)
		expect(t, w, 200)
		var reply struct {
			Data struct {
				CanCreate bool `json:"can_create_users"`
			} `json:"data"`
		}
		if err := json.Unmarshal(w.Body.Bytes(), &reply); err != nil {
			t.Fatal(err)
		}
		if reply.Data.CanCreate != (name == a.Config.UserAdmin && a.Config.UserAdmin != "") {
			t.Fatal("登录权限返回错误")
		}
		return w.Result().Cookies()[0]
	}
	body := map[string]string{"username": "new_user", "password": "password123"}
	expect(t, request(t, r, "POST", "/api/users", body, nil), 401)
	for _, name := range []string{"admin", "Owner_test"} {
		cookie := login(name)
		expect(t, request(t, r, "POST", "/api/users", body, cookie), 403)
		expect(t, request(t, r, "PUT", "/api/users/"+owner.ID+"/password", map[string]string{"password": "changed12345"}, cookie), 403)
		expect(t, request(t, r, "DELETE", "/api/users/"+owner.ID, nil, cookie), 403)
		expect(t, request(t, r, "GET", "/api/users", nil, cookie), 200)
	}
	users, err := a.Auth.List()
	if err != nil || len(users) != 3 {
		t.Fatal("越权请求修改了用户数据", err)
	}
	cookie := login("owner_test")
	expect(t, request(t, r, "POST", "/api/users", body, cookie), 200)
	users, err = a.Auth.List()
	if err != nil || len(users) != 4 {
		t.Fatal("owner_test 未成功新增用户", err)
	}
	a.Config.UserAdmin = ""
	expect(t, request(t, r, "POST", "/api/users", body, cookie), 403)
	// 普通用户仍可修改自己的密码。
	expect(t, request(t, r, "PUT", "/api/account/password", map[string]string{"old_password": "password123", "password": "changed12345"}, login("admin")), 200)
}
