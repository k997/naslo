package immich

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"log"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"naslo/internal/errs"
)

// §6.4/§6.5 客户端面钉测:创建用户的请求形状逐字(推荐请求七个字段)、
// 读回最小观测、上游约束拒绝如实上抛、logout 撤销原语。

func TestCreateUserContract(t *testing.T) {
	var got map[string]any
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/api/admin/users" {
			t.Fatalf("hit %q", r.URL.Path)
		}
		if r.Header.Get("Authorization") != "Bearer admin-key" {
			t.Fatalf("management bearer missing")
		}
		_ = json.NewDecoder(r.Body).Decode(&got)
		w.WriteHeader(http.StatusCreated)
		_, _ = w.Write([]byte(`{"id":"u-uuid-1","email":"naslo-p@users.invalid","name":"Alice","storageLabel":"p1","isAdmin":false,"shouldChangePassword":false}`))
	}))
	defer srv.Close()

	u, err := CreateUser(context.Background(), srv.Client(), srv.URL, "admin-key", CreateUserInput{
		Email:        "naslo-p@users.invalid",
		Password:     strings.Repeat("aB3c9d2e", 4),
		Name:         "Alice",
		StorageLabel: "p1",
	})
	if err != nil {
		t.Fatalf("create user: %v", err)
	}
	if u.ID != "u-uuid-1" || u.Email != "naslo-p@users.invalid" || u.StorageLabel != "p1" || u.IsAdmin {
		t.Fatalf("user read-back drifted: %+v", u)
	}
	// §6.4 推荐请求逐字的三个常 false。
	for k, want := range map[string]any{"shouldChangePassword": false, "notify": false, "isAdmin": false} {
		v, ok := got[k].(bool)
		if !ok || v != want {
			t.Fatalf("create-user field %q = %v, want %v", k, got[k], want)
		}
	}

	// email 撞已存在用户:上游 400 typed 拒(DEPENDENCY_BLOCKED,确定性
	// 冲突不预读探测)。naslo-9n2z0:上游体词("already exists")不进客户
	// 端信封,只进服务端日志。
	taken := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusBadRequest)
		_, _ = w.Write([]byte(`{"message":"The user already exists","error":"Bad Request","statusCode":400}`))
	}))
	defer taken.Close()
	var takenLog bytes.Buffer
	oldW := log.Writer()
	log.SetOutput(&takenLog)
	defer log.SetOutput(oldW)
	_, takenRefused := CreateUser(context.Background(), taken.Client(), taken.URL, "admin-key", CreateUserInput{
		Email: "naslo-p@users.invalid", Password: strings.Repeat("aB3c9d2e", 4), Name: "Alice",
	})
	var takenErr *errs.Error
	if !errors.As(takenRefused, &takenErr) || takenErr.Code != errs.CodeDependencyBlocked {
		t.Fatalf("duplicate-user refusal lost the typed code: %v", takenRefused)
	}
	if strings.Contains(takenRefused.Error(), "already exists") {
		t.Fatalf("duplicate-user refusal leaks the upstream body: %v", takenRefused)
	}
	if !strings.Contains(takenLog.String(), "already exists") {
		t.Fatalf("server log lost the upstream reason: %q", takenLog.String())
	}

	if _, err := CreateUser(context.Background(), srv.Client(), srv.URL, "", CreateUserInput{
		Email: "e@x", Password: strings.Repeat("aB3c9d2e", 4), Name: "n",
	}); err == nil {
		t.Fatalf("bearer-less user creation accepted")
	}
	if _, err := CreateUser(context.Background(), srv.Client(), srv.URL, "admin-key", CreateUserInput{
		Email: "e@x", Password: "weak", Name: "n",
	}); err == nil {
		t.Fatalf("weak user password accepted")
	}
}

func TestLogoutContract(t *testing.T) {
	var sawBearer string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/api/auth/logout" {
			t.Fatalf("hit %q", r.URL.Path)
		}
		sawBearer = r.Header.Get("Authorization")
		w.WriteHeader(http.StatusOK)
	}))
	defer srv.Close()
	if err := Logout(context.Background(), srv.Client(), srv.URL, "user-token"); err != nil {
		t.Fatalf("logout: %v", err)
	}
	if sawBearer != "Bearer user-token" {
		t.Fatalf("logout bearer drifted: %q", sawBearer)
	}
	if err := Logout(context.Background(), srv.Client(), srv.URL, ""); err == nil {
		t.Fatalf("bearer-less logout accepted")
	}
}

// naslo-c4yr 恢复面客户端钉测(v3.2.4 契约):searchUsersAdmin 全量观测
// (x-api-key、200 数组、逐元素最小形状)与 updateUserAdmin 部分更新
// (PUT /{id}、只提交要改的字段、200 读回、无 key/坏 id/弱口令拒绝)。
func TestSearchAdminUsersContract(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/api/admin/users" || r.Method != http.MethodGet {
			t.Fatalf("hit %s %q", r.Method, r.URL.Path)
		}
		if r.Header.Get(APIKeyHeaderName) != "mgmt-key" {
			t.Fatalf("search credential = %q, want x-api-key", r.Header.Get(APIKeyHeaderName))
		}
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(`[{"id":"u-1","email":"naslo-p@users.invalid","name":"Alice","storageLabel":"p1","isAdmin":false},` +
			`{"id":"u-2","email":"naslo-q@users.invalid","name":"Bob","storageLabel":null,"isAdmin":false}]`))
	}))
	defer srv.Close()
	users, err := SearchAdminUsersWithKey(context.Background(), srv.Client(), srv.URL, "mgmt-key")
	if err != nil {
		t.Fatalf("search admin users: %v", err)
	}
	// null/缺席 storageLabel 的诚实词形是空串(最小解码不承载 null 语义)。
	if len(users) != 2 || users[0].ID != "u-1" || users[0].Email != "naslo-p@users.invalid" || users[1].StorageLabel != "" {
		t.Fatalf("search read-back drifted: %+v", users)
	}
	if _, err := SearchAdminUsersWithKey(context.Background(), srv.Client(), srv.URL, ""); err == nil {
		t.Fatalf("key-less search accepted")
	}

	badShape := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		_, _ = w.Write([]byte(`[{"id":"","email":"x@y.invalid"}]`))
	}))
	defer badShape.Close()
	if _, err := SearchAdminUsersWithKey(context.Background(), badShape.Client(), badShape.URL, "mgmt-key"); err == nil || !strings.Contains(err.Error(), "not the pinned contract shape") {
		t.Fatalf("entry without id not refused: %v", err)
	}
}

func TestUpdateUserWithKeyContract(t *testing.T) {
	var gotPath, gotMethod, gotKey string
	var gotBody map[string]any
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		gotPath, gotMethod, gotKey = r.URL.Path, r.Method, r.Header.Get(APIKeyHeaderName)
		_ = json.NewDecoder(r.Body).Decode(&gotBody)
		_, _ = w.Write([]byte(`{"id":"u-1","email":"naslo-p@users.invalid","name":"Alice-2","storageLabel":"p1","isAdmin":false}`))
	}))
	defer srv.Close()
	u, err := UpdateUserWithKey(context.Background(), srv.Client(), srv.URL, "mgmt-key", "u-1", AdminUserUpdate{
		Password: strings.Repeat("aB3c9d2e", 4), Name: "Alice-2", StorageLabel: "p1",
	})
	if err != nil {
		t.Fatalf("update user: %v", err)
	}
	if gotPath != "/api/admin/users/u-1" || gotMethod != http.MethodPut || gotKey != "mgmt-key" {
		t.Fatalf("update request drifted: %s %s key=%q", gotMethod, gotPath, gotKey)
	}
	// 部分更新提交面:只带要改的字段(口令/名字/标签/不改密标记)。
	for _, k := range []string{"email", "isAdmin", "quotaSizeInBytes", "pinCode"} {
		if _, present := gotBody[k]; present {
			t.Fatalf("update body leaked unrequested field %q: %v", k, gotBody)
		}
	}
	if gotBody["shouldChangePassword"] != false {
		t.Fatalf("update shouldChangePassword = %v, want false (§6.4 逐字)", gotBody["shouldChangePassword"])
	}
	if u.ID != "u-1" || u.Email != "naslo-p@users.invalid" || u.Name != "Alice-2" {
		t.Fatalf("update read-back drifted: %+v", u)
	}

	// storage label 撞占用:上游 400 typed 拒(DEPENDENCY_BLOCKED)。
	// naslo-9n2z0:上游体词("Storage label already in use")不进客户端
	// 信封,只进服务端日志。
	refused := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		w.WriteHeader(http.StatusBadRequest)
		_, _ = w.Write([]byte(`{"message":"Storage label already in use by another account","error":"Bad Request","statusCode":400}`))
	}))
	defer refused.Close()
	var labelLog bytes.Buffer
	labelOld := log.Writer()
	log.SetOutput(&labelLog)
	defer log.SetOutput(labelOld)
	_, labelRefused := UpdateUserWithKey(context.Background(), refused.Client(), refused.URL, "mgmt-key", "u-1", AdminUserUpdate{
		Password: strings.Repeat("aB3c9d2e", 4), Name: "n", StorageLabel: "taken",
	})
	var labelErr *errs.Error
	if !errors.As(labelRefused, &labelErr) || labelErr.Code != errs.CodeDependencyBlocked {
		t.Fatalf("duplicate storage label refusal lost the typed code: %v", labelRefused)
	}
	if strings.Contains(labelRefused.Error(), "Storage label already in use") {
		t.Fatalf("duplicate storage label refusal leaks the upstream body: %v", labelRefused)
	}
	if !strings.Contains(labelLog.String(), "Storage label already in use") {
		t.Fatalf("server log lost the upstream reason: %q", labelLog.String())
	}

	// 准入拒绝:无 key、路径注入 id、弱口令、空名。
	valid := AdminUserUpdate{Password: strings.Repeat("aB3c9d2e", 4), Name: "n"}
	if _, err := UpdateUserWithKey(context.Background(), srv.Client(), srv.URL, "", "u-1", valid); err == nil {
		t.Fatal("key-less update accepted")
	}
	if _, err := UpdateUserWithKey(context.Background(), srv.Client(), srv.URL, "mgmt-key", "../admin", valid); err == nil {
		t.Fatal("path-injecting user id accepted")
	}
	if _, err := UpdateUserWithKey(context.Background(), srv.Client(), srv.URL, "mgmt-key", "u-1", AdminUserUpdate{Password: "weak", Name: "n"}); err == nil {
		t.Fatal("weak update password accepted")
	}
	if _, err := UpdateUserWithKey(context.Background(), srv.Client(), srv.URL, "mgmt-key", "u-1", AdminUserUpdate{Password: strings.Repeat("aB3c9d2e", 4)}); err == nil {
		t.Fatal("name-less update accepted")
	}
}
