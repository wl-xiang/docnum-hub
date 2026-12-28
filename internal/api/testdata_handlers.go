package api

import (
	"context"
	"database/sql"
	"fmt"
	"math/rand"
	"net/http"
	"sort"
	"strings"
	"time"

	"golang.org/x/crypto/bcrypt"

	"docnumhub/internal/auditlog"
	"docnumhub/internal/auth"
	"docnumhub/internal/platform"
)

// 测试账号统一密码（产品要求固定为 test@1234；仅密码强度策略与首登改密为测试便利例外，
// 其余用户创建校验、落库字段、created_by 与 user_created 审计均复用真实创建流程）。
const testDataPassword = "test@1234"

type testDataUserOut struct {
	ID          string              `json:"id"`
	Username    string              `json:"username"`
	DisplayName string              `json:"display_name"`
	Joined      bool                `json:"joined"`
	Workspaces  []testDataMemberOut `json:"workspaces"`
}

type testDataMemberOut struct {
	WorkspaceID   string   `json:"workspace_id"`
	WorkspaceName string   `json:"workspace_name"`
	WorkspaceCode string   `json:"workspace_code"`
	Roles         []string `json:"roles"`
}

type testDataWorkspaceOut struct {
	ID      string                       `json:"id"`
	Name    string                       `json:"name"`
	Code    string                       `json:"code"`
	Members []testDataWorkspaceMemberOut `json:"members"`
}

type testDataWorkspaceMemberOut struct {
	UserID      string   `json:"user_id"`
	Username    string   `json:"username"`
	DisplayName string   `json:"display_name"`
	Roles       []string `json:"roles"`
}

type genTestUser struct {
	id, username, displayName string
	joined                    bool
	order                     int
}

type genTestWorkspace struct {
	id, name, code string
}

func (s *Server) handleGenerateTestData(w http.ResponseWriter, r *http.Request) {
	actor, _ := auth.UserFrom(r.Context())
	meta := s.metaFrom(r)
	rng := rand.New(rand.NewSource(time.Now().UnixNano()))

	wsCount := 2 + rng.Intn(3)       // 2–4 个工作区
	userCount := 6 + rng.Intn(5)     // 6–10 个用户
	unjoinedCount := 2 + rng.Intn(2) // 至少 2 个用户不加入任何工作区
	joinedCount := userCount - unjoinedCount

	suffix := func(n int) string {
		return strings.ReplaceAll(platform.UUID(), "-", "")[:n]
	}
	agencies := []string{"市政府办公厅", "市委组织部", "市财政局", "市教育局", "市发展改革委", "市审计局", "市人力资源社会保障局", "市住房城乡建设局", "市市场监管局", "市政务服务管理局"}
	divisions := []string{"综合处", "秘书科", "政策法规科", "文件管理科", "信息中心", "办公室"}
	surnames := []string{"张", "王", "李", "赵", "陈", "刘", "杨", "黄", "周", "吴", "徐", "孙", "马", "朱", "胡", "郭"}
	givenNames := []string{"伟", "芳", "娜", "敏", "静", "丽", "强", "磊", "军", "洋", "勇", "艳", "杰", "涛", "明", "超", "霞", "平", "刚", "桂英"}

	// 1. 按真实「创建用户」流程逐个创建测试账号（字段校验、落库、created_by、user_created 审计一致）。
	users := make([]genTestUser, 0, userCount)
	for i := 0; i < userCount; i++ {
		username := "test_" + strings.ToLower(suffix(6))
		displayName := fmt.Sprintf("%s%s（测试%02d）", surnames[rng.Intn(len(surnames))], givenNames[rng.Intn(len(givenNames))], i+1)
		if err := validateNewUserFields(username, displayName); err != nil {
			s.fail(w, r, err)
			return
		}
		hashBytes, hErr := bcrypt.GenerateFromPassword([]byte(testDataPassword), s.cfg.BcryptCost)
		if hErr != nil {
			s.fail(w, r, hErr)
			return
		}
		var id string
		txErr := s.db.WithWriteTx(r.Context(), func(ctx context.Context, conn *sql.Conn) error {
			var e error
			id, e = createUserRecord(ctx, conn, newUserRecord{
				Username: username, DisplayName: displayName, PasswordHash: string(hashBytes),
				MustChangePassword: false, ActorID: actor.ID, Meta: meta,
			})
			return e
		})
		if txErr != nil {
			s.fail(w, r, txErr)
			return
		}
		users = append(users, genTestUser{id: id, username: username, displayName: displayName, order: i})
	}

	// 随机洗牌：前 joinedCount 个用户加入工作区，其余用户不加入任何工作区。
	perm := rng.Perm(userCount)
	joinedIdx := perm[:joinedCount]
	joinedSet := map[int]bool{}
	for _, idx := range joinedIdx {
		joinedSet[idx] = true
	}
	for i := range users {
		users[i].joined = joinedSet[i]
	}

	// 2. 按真实「创建工作区」流程创建（默认导出设置、初始管理员、workspace_created 审计、导出计划热注册）。
	workspaces := make([]genTestWorkspace, 0, wsCount)
	membership := map[string]map[string]map[string]bool{}
	ensureMemberMap := func(wsID, uid string) map[string]bool {
		if membership[wsID] == nil {
			membership[wsID] = map[string]map[string]bool{}
		}
		if membership[wsID][uid] == nil {
			membership[wsID][uid] = map[string]bool{}
		}
		return membership[wsID][uid]
	}
	initialAdminIdx := make([]int, wsCount)
	for wi := 0; wi < wsCount; wi++ {
		adminIdx := joinedIdx[rng.Intn(len(joinedIdx))]
		initialAdminIdx[wi] = adminIdx
		var id, name, code string
		var lastErr error
		for attempt := 0; attempt < 3; attempt++ {
			code = "TD-" + strings.ToUpper(suffix(8))
			name = fmt.Sprintf("测试工作区·%s%s（%s）", agencies[rng.Intn(len(agencies))], divisions[rng.Intn(len(divisions))], strings.ToUpper(suffix(4)))
			id, lastErr = s.createWorkspace(r.Context(), createWorkspaceInput{
				Name: name, Code: code, AdminUserIDs: []string{users[adminIdx].id}, ActorID: actor.ID, Meta: meta,
			})
			if lastErr == nil || !platform.IsUniqueViolation(lastErr) {
				break
			}
		}
		if lastErr != nil {
			s.fail(w, r, lastErr)
			return
		}
		workspaces = append(workspaces, genTestWorkspace{id: id, name: name, code: code})
		ensureMemberMap(id, users[adminIdx].id)["workspace_admin"] = true
	}

	// 3. 按真实「添加成员」流程加入工作区：每个工作区保证有管理员、审核员与普通成员。
	addMember := func(wsIdx, userIdx int, roles []string) error {
		if roles == nil {
			roles = []string{}
		}
		wsID := workspaces[wsIdx].id
		uid := users[userIdx].id
		if membership[wsID] != nil && membership[wsID][uid] != nil {
			return nil
		}
		if err := s.addWorkspaceMember(r.Context(), addMemberInput{
			WorkspaceID: wsID, UserID: uid, Roles: roles, ActorID: actor.ID, Meta: meta,
		}); err != nil {
			return err
		}
		roleMap := ensureMemberMap(wsID, uid)
		for _, role := range roles {
			roleMap[role] = true
		}
		return nil
	}
	for wi := 0; wi < wsCount; wi++ {
		adminIdx := initialAdminIdx[wi]
		reviewerIdx := adminIdx
		if len(joinedIdx) > 1 {
			for reviewerIdx == adminIdx {
				reviewerIdx = joinedIdx[rng.Intn(len(joinedIdx))]
			}
		}
		if err := addMember(wi, reviewerIdx, []string{"reviewer"}); err != nil {
			s.fail(w, r, err)
			return
		}
		if len(joinedIdx) > 2 {
			plainIdx := reviewerIdx
			for plainIdx == adminIdx || plainIdx == reviewerIdx {
				plainIdx = joinedIdx[rng.Intn(len(joinedIdx))]
			}
			if err := addMember(wi, plainIdx, []string{}); err != nil {
				s.fail(w, r, err)
				return
			}
		}
	}
	userWorkspaceCount := func(uid string) int {
		n := 0
		for _, ws := range workspaces {
			if membership[ws.id] != nil && membership[ws.id][uid] != nil {
				n++
			}
		}
		return n
	}
	randomRoles := func() []string {
		n := rng.Intn(100)
		switch {
		case n < 20:
			return []string{"workspace_admin"}
		case n < 50:
			return []string{"reviewer"}
		default:
			return []string{}
		}
	}
	for _, ui := range joinedIdx {
		uid := users[ui].id
		if userWorkspaceCount(uid) == 0 {
			wi := rng.Intn(wsCount)
			for membership[workspaces[wi].id] != nil && membership[workspaces[wi].id][uid] != nil {
				wi = (wi + 1) % wsCount
			}
			if err := addMember(wi, ui, randomRoles()); err != nil {
				s.fail(w, r, err)
				return
			}
		}
		// 一部分用户额外加入第二个工作区，模拟跨工作区兼职场景。
		if wsCount > 1 && rng.Intn(100) < 35 {
			wi := rng.Intn(wsCount)
			for attempts := 0; attempts < wsCount; attempts++ {
				cand := (wi + attempts) % wsCount
				if membership[workspaces[cand].id] == nil || membership[workspaces[cand].id][uid] == nil {
					if err := addMember(cand, ui, randomRoles()); err != nil {
						s.fail(w, r, err)
						return
					}
					break
				}
			}
		}
	}

	actualJoined, actualUnjoined := 0, 0
	for _, u := range users {
		if userWorkspaceCount(u.id) > 0 {
			actualJoined++
		} else {
			actualUnjoined++
		}
	}

	// 写入本次批量生成的汇总审计（单条用户/工作区/成员创建审计已由上述真实创建流程分别记录）。
	summaryErr := s.db.WithWriteTx(r.Context(), func(ctx context.Context, conn *sql.Conn) error {
		return auditlog.Write(ctx, conn, auditlog.Entry{
			ActorID: actor.ID, Action: "test_data_generated", TargetType: "system", TargetID: "test_data",
			Reason: "超级管理员通过真实创建流程生成随机测试数据",
			After:  map[string]any{"workspace_count": wsCount, "user_count": userCount, "joined_user_count": actualJoined, "unjoined_user_count": actualUnjoined},
			IP:     meta.IP, UserAgent: meta.UserAgent, RequestID: meta.RequestID,
		})
	})
	if summaryErr != nil {
		s.fail(w, r, summaryErr)
		return
	}

	// 组装返回结构：工作区及其成员、用户及其工作区角色。
	wsOut := make([]testDataWorkspaceOut, 0, wsCount)
	for _, ws := range workspaces {
		members := []testDataWorkspaceMemberOut{}
		uids := make([]string, 0, len(membership[ws.id]))
		for uid := range membership[ws.id] {
			uids = append(uids, uid)
		}
		sort.Slice(uids, func(i, j int) bool {
			return userNameByID(users, uids[i]) < userNameByID(users, uids[j])
		})
		for _, uid := range uids {
			u := userByID(users, uid)
			members = append(members, testDataWorkspaceMemberOut{
				UserID: u.id, Username: u.username, DisplayName: u.displayName, Roles: sortedRoles(membership[ws.id][uid]),
			})
		}
		wsOut = append(wsOut, testDataWorkspaceOut{ID: ws.id, Name: ws.name, Code: ws.code, Members: members})
	}
	usersOut := make([]testDataUserOut, 0, userCount)
	for _, u := range users {
		wsList := []testDataMemberOut{}
		for _, ws := range workspaces {
			if roles, ok := membership[ws.id][u.id]; ok {
				wsList = append(wsList, testDataMemberOut{WorkspaceID: ws.id, WorkspaceName: ws.name, WorkspaceCode: ws.code, Roles: sortedRoles(roles)})
			}
		}
		usersOut = append(usersOut, testDataUserOut{ID: u.id, Username: u.username, DisplayName: u.displayName, Joined: len(wsList) > 0, Workspaces: wsList})
	}

	platform.WriteJSON(w, 201, map[string]any{
		"password":            testDataPassword,
		"workspace_count":     wsCount,
		"user_count":          userCount,
		"joined_user_count":   actualJoined,
		"unjoined_user_count": actualUnjoined,
		"workspaces":          wsOut,
		"users":               usersOut,
	})
}

func userByID(users []genTestUser, id string) genTestUser {
	for _, u := range users {
		if u.id == id {
			return u
		}
	}
	return genTestUser{}
}

func userNameByID(users []genTestUser, id string) string {
	return userByID(users, id).displayName
}

func sortedRoles(roles map[string]bool) []string {
	out := make([]string, 0, len(roles))
	for r := range roles {
		out = append(out, r)
	}
	sort.Strings(out)
	return out
}
