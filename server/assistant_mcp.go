package main

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"net/http"
	"slices"
	"strings"
	"time"

	"github.com/modelcontextprotocol/go-sdk/mcp"
)

type assistantSession struct {
	tx              *sql.Tx
	id, uid, origin string
	games           []string
	writable        bool
	writes          []string
	briefingPrefs   briefingProfile
	prefs           Prefs
	revision        int
	book            cycleBook
	at              time.Time
}

func (s *assistantSession) allowed(game string) bool { return slices.Contains(s.games, game) }

type toolResult = map[string]any

var (
	errGrant    = errors.New("助手未获授权或授权已失效，请回到 Gentian 重新连接")
	errQuery    = errors.New("请指定已授权的游戏、有效日期及类型，查询区间最长 31 天")
	errOutdated = errors.New("项目已变化、失效或超出范围，请重新查询并核对后再操作")
	errCursor   = errors.New("增量游标已过期或查询条件已变化，请重新获取完整简报")
	errProfile  = errors.New("请检查简报时区、时刻、范围和栏目")
	errTool     = errors.New("查询暂时失败，请稍后重试")
)

func assistantTool[T any](a *App, server *mcp.Server, name, description string, read bool, fn func(*assistantSession, T) (toolResult, error)) {
	mcp.AddTool(server, &mcp.Tool{Name: name, Description: description, Annotations: &mcp.ToolAnnotations{ReadOnlyHint: read, IdempotentHint: strings.HasPrefix(name, "set_"), DestructiveHint: new(bool), OpenWorldHint: new(bool)}},
		func(ctx context.Context, req *mcp.CallToolRequest, in T) (*mcp.CallToolResult, toolResult, error) {
			if req.Extra == nil || req.Extra.TokenInfo == nil {
				return nil, nil, errGrant
			}
			ti := req.Extra.TokenInfo
			if !a.limit("assistant:"+ti.UserID, 120, 60) || strings.HasPrefix(name, "preview_") && !a.limit("draft:"+ti.UserID, 15, 600) {
				return nil, nil, errors.New("请求过于频繁，请稍后再试")
			}
			tx, err := a.db.BeginTx(ctx, nil)
			if err != nil {
				return nil, nil, errTool
			}
			defer tx.Rollback()
			s := &assistantSession{tx: tx, uid: ti.UserID, origin: a.origin, at: time.Now().Truncate(time.Second)}
			var raw, extras string
			err = tx.QueryRow(`SELECT id,games,writable,writes FROM assistant_grants WHERE access_hash=? AND uid=? AND audience=? AND access_until>? AND expires>?`, ti.Extra["key"], ti.UserID, a.origin+"/mcp", now(), now()).Scan(&s.id, &raw, &s.writable, &extras)
			if err != nil || json.Unmarshal([]byte(raw), &s.games) != nil || len(s.games) == 0 {
				return nil, nil, errGrant
			}
			s.writes = strings.Fields(extras)
			s.prefs, s.revision, err = accountPrefs(tx, s.uid)
			if err != nil {
				return nil, nil, errTool
			}
			s.briefingPrefs, err = readBriefing(tx, s.uid, s.prefs)
			if err != nil {
				return nil, nil, errTool
			}
			s.book, err = readCycles(tx)
			if err != nil {
				return nil, nil, errTool
			}
			result, err := fn(s, in)
			if err != nil {
				if !slices.Contains([]error{errGrant, errQuery, errDraft, errStaleTask, errOutdated, errCursor, errProfile}, err) {
					err = errTool
				}
				return nil, nil, err
			}
			if _, err = tx.Exec("UPDATE assistant_grants SET accessed=?,action=?,connected=connected OR ? WHERE id=?", now(), name, read, s.id); err != nil || tx.Commit() != nil {
				return nil, nil, errTool
			}
			return nil, result, nil
		})
}
func (a *App) mcpHandler() http.Handler {
	server := mcp.NewServer(&mcp.Implementation{Name: "gentian", Version: buildVersion}, nil)
	assistantTool(a, server, "list_subscriptions", "查看已授权游戏的订阅和可选任务。publicGames 是可申请新增的公开游戏列表。", true, (*assistantSession).subscriptions)
	assistantTool(a, server, "get_briefing", "查询清单、今日关注、变更、未兑换码、速读和日程。默认未来24小时。计划任务使用 scheduled=true，遵守 silent。普通查询不会推进计划任务去重。", true, (*assistantSession).briefing)
	assistantTool(a, server, "list_schedule", "读取已授权游戏的日程，包含待确认和取消项。from 含当天，until 不含当天。", true, (*assistantSession).schedule)
	assistantTool(a, server, "preview_subscription", "调整任务、活动、整款游戏或单场前瞻发码。只生成一次性预览，需用户在 Gentian 网页确认。不能代为确认。", false, (*assistantSession).preview)
	assistantTool(a, server, "set_completion", "仅应用户明确请求完成或撤销指定本期任务，用清单中的 instance ID、version 和目标 done。", false, (*assistantSession).setCompletion)
	assistantTool(a, server, "list_codes", "查询已授权游戏的前瞻场次、口令、兑换标记、奖励、来源、截止和生效提醒规则。", true, (*assistantSession).listCodes)
	assistantTool(a, server, "preview_briefing", "预览个人简报偏好变更，必须由用户在网页确认。不会创建定时任务。", false, (*assistantSession).previewBriefing)
	assistantTool(a, server, "set_event_completion", "仅应明确请求标记或撤销已订阅的进行中活动。使用最新日程的 id、sequence 和账号 revision。", false, (*assistantSession).setEvent)
	assistantTool(a, server, "set_code_marks", "仅应明确请求批量标记同一场口令或撤销，不代为兑换。使用 list_codes 的场次 drop、revision 和口令 ids。", false, (*assistantSession).setCodes)
	assistantTool(a, server, "set_changes_seen", "仅应明确请求按简报中确切的变动 ids 标为已读，不能代替用户确认其他变动。", false, (*assistantSession).setSeen)
	return mcp.NewStreamableHTTPHandler(func(*http.Request) *mcp.Server { return server }, &mcp.StreamableHTTPOptions{Stateless: true, JSONResponse: true})
}
func (s *assistantSession) subscriptions(_ struct{}) (toolResult, error) {
	rules := map[string]Rule{}
	for _, game := range s.games {
		if rule, ok := s.prefs.Games[game]; ok {
			rules[game] = rule
		}
	}
	tasks := []cycleSpec{}
	for _, c := range s.book.catalog(s.at) {
		if s.allowed(c.Game) {
			tasks = append(tasks, c)
		}
	}
	overrides := map[string]codeRule{}
	for id, r := range s.prefs.DropRules {
		if parts := dropIDPattern.FindStringSubmatch(id); parts != nil && s.allowed(parts[1]) {
			overrides[id] = r
		}
	}
	return toolResult{"dropRules": overrides, "scopes": strings.Fields(scopeString(s.writable, s.writes...)), "briefing": s.briefingPrefs, "assistant": s.origin + "/subscriptions/ai", "publicGames": games, "allowed": s.games, "subscriptions": rules, "tasks": tasks, "reminders": s.prefs.Routine, "canComplete": s.writable, "manage": s.origin + "/subscriptions/tasks"}, nil
}
func (s *assistantSession) setCompletion(in completionInput) (toolResult, error) {
	if !s.writable {
		return nil, errGrant
	}
	t, err := completeTask(s.tx, s.uid, s.games, in, s.at)
	return toolResult{"task": t, "undo": s.origin + "/subscriptions/tasks"}, err
}
