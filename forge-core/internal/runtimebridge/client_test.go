package runtimebridge

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	model "forgeos/forge-core/internal/runtimebridge/model"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func TestSnapshotUsesFixedArgumentsAndSanitizedResponse(t *testing.T) {
	appState := filepath.Join(t.TempDir(), "server-state")
	runtimeState := filepath.Join(t.TempDir(), "runtime-state")
	makeDirectory(t, appState)
	makeDirectory(t, runtimeState)
	executable := filepath.Join(t.TempDir(), "runtime-rpc")
	database := filepath.Join(runtimeState, "hub.sqlite3")
	response := `{"snapshot":{"scope":{"kind":"global"},"projects":[{"id":"p1","name":"sample","created_at_ms":1}],"conversations":[],"groups":[],"group_project_members":[]},"cursor":9}`
	writeFake(t, executable, responseScript(database, response))
	client, err := New(Config{
		Executable: executable, AppServerStateDir: appState,
		RuntimeStateDir: runtimeState, Timeout: time.Second,
	})
	if err != nil {
		t.Fatal(err)
	}
	result, err := client.SnapshotAtCursor(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	if result.Cursor != 9 || len(result.Snapshot.Projects) != 1 || result.Snapshot.Projects[0].ID != "p1" {
		t.Fatalf("snapshot result = %#v", result)
	}
}

func TestChangesAfterValidatesContiguousBoundedPage(t *testing.T) {
	appState := filepath.Join(t.TempDir(), "server-state")
	runtimeState := filepath.Join(t.TempDir(), "runtime-state")
	makeDirectory(t, appState)
	makeDirectory(t, runtimeState)
	executable := filepath.Join(t.TempDir(), "runtime-rpc")
	database := filepath.Join(runtimeState, "hub.sqlite3")
	response := `{"after_cursor":0,"next_cursor":1,"head_cursor":2,"has_more":true,"changes":[{"cursor":1,"schema_version":1,"conversation_id":"c1","entity_id":"c1","aggregate_version":1,"kind":"conversation_created","created_at_ms":1}]}`
	writeFake(t, executable, responseScript(database, response))
	client, err := New(Config{Executable: executable, AppServerStateDir: appState, RuntimeStateDir: runtimeState})
	if err != nil {
		t.Fatal(err)
	}
	page, err := client.ChangesAfter(context.Background(), 0, 10)
	if err != nil {
		t.Fatal(err)
	}
	if page.NextCursor != 1 || !page.HasMore || page.Changes[0].Kind != "conversation_created" {
		t.Fatalf("change page = %#v", page)
	}
	if _, err := client.ChangesAfter(context.Background(), 0, maxChangeLimit+1); err == nil {
		t.Fatal("over-limit request succeeded")
	}
}

func TestConversationPromptsUsesBoundedSanitizedPage(t *testing.T) {
	appState := filepath.Join(t.TempDir(), "server-state")
	runtimeState := filepath.Join(t.TempDir(), "runtime-state")
	makeDirectory(t, appState)
	makeDirectory(t, runtimeState)
	executable := filepath.Join(t.TempDir(), "runtime-rpc")
	database := filepath.Join(runtimeState, "hub.sqlite3")
	result := `{"conversation_id":"c1","prompts":[{"id":"p3","conversation_id":"c1","role":"assistant","content":"answer","created_at_ms":3},{"id":"p2","conversation_id":"c1","role":"user","content":"question","created_at_ms":2}],"next_cursor":{"created_at_ms":2,"prompt_id":"p2"},"has_more":true}`
	writeFake(t, executable, responseScript(database, result))
	client, err := New(Config{Executable: executable, AppServerStateDir: appState, RuntimeStateDir: runtimeState})
	if err != nil {
		t.Fatal(err)
	}
	page, err := client.ConversationPrompts(context.Background(), "c1", nil, 2)
	if err != nil {
		t.Fatal(err)
	}
	if len(page.Prompts) != 2 || page.Prompts[0].ID != "p3" || page.NextCursor == nil ||
		page.NextCursor.PromptID != "p2" || !page.HasMore {
		t.Fatalf("Prompt page = %#v", page)
	}
	if _, err := client.ConversationPrompts(context.Background(), " ", nil, 1); err == nil {
		t.Fatal("blank model.Conversation ID was accepted")
	}
	if _, err := client.ConversationPrompts(context.Background(), "c1", nil, maxPromptPageLimit+1); err == nil {
		t.Fatal("over-limit Prompt page was accepted")
	}
}

func TestOwnedConversationUsesV2ResponseEnvelope(t *testing.T) {
	appState := filepath.Join(t.TempDir(), "server-state")
	runtimeState := filepath.Join(t.TempDir(), "runtime-state")
	makeDirectory(t, appState)
	makeDirectory(t, runtimeState)
	executable := filepath.Join(t.TempDir(), "runtime-rpc")
	database := filepath.Join(runtimeState, "hub.sqlite3")
	result := `{"id":"c1","scope":{"kind":"global"},"title":"shared","created_at_ms":1,"updated_at_ms":1}`
	writeFake(t, executable, responseScriptVersion(database, result, writeProtocolVersion))
	client, err := New(Config{Executable: executable, AppServerStateDir: appState, RuntimeStateDir: runtimeState})
	if err != nil {
		t.Fatal(err)
	}
	conversation, err := client.CreateOwnedConversation(context.Background(), model.Owner{
		Issuer: "https://identity.example", Subject: "account-42", TenantID: "tenant-slate",
	}, model.ConversationScope{Kind: "global"}, "shared", "create-key-1")
	if err != nil || conversation.ID != "c1" {
		t.Fatalf("owned model.Conversation = %#v, error %v", conversation, err)
	}

	writeFake(t, executable, responseScript(database, result))
	if _, err := client.CreateOwnedConversation(context.Background(), model.Owner{
		Issuer: "https://identity.example", Subject: "account-42", TenantID: "tenant-slate",
	}, model.ConversationScope{Kind: "global"}, "shared", "create-key-1"); err == nil || err.(*Error).Code != "invalid_runtime_response" {
		t.Fatalf("write accepted a v1 response envelope: %v", err)
	}
}

func TestGetOwnedConversationRejectsForeignResponseID(t *testing.T) {
	appState := filepath.Join(t.TempDir(), "server-state")
	runtimeState := filepath.Join(t.TempDir(), "runtime-state")
	makeDirectory(t, appState)
	makeDirectory(t, runtimeState)
	executable := filepath.Join(t.TempDir(), "runtime-rpc")
	database := filepath.Join(runtimeState, "hub.sqlite3")
	result := `{"conversation":{"id":"conversation-other","scope":{"kind":"global"},"title":"shared","created_at_ms":1,"updated_at_ms":1},"aggregate_version":1}`
	writeFake(t, executable, responseScript(database, result))
	client, err := New(Config{Executable: executable, AppServerStateDir: appState, RuntimeStateDir: runtimeState})
	if err != nil {
		t.Fatal(err)
	}
	owner := model.Owner{Issuer: "https://identity.example", Subject: "account-42", TenantID: "tenant-slate"}
	if _, err := client.GetOwnedConversation(context.Background(), owner, "conversation-requested"); err == nil || err.(*Error).Code != "invalid_runtime_response" {
		t.Fatalf("foreign Conversation detail response was accepted: %v", err)
	}
}

func TestPromptPageValidationRejectsLeakageGapsAndOversizedContent(t *testing.T) {
	valid := []byte(`{"conversation_id":"c1","prompts":[{"id":"p2","conversation_id":"c1","role":"user","content":"new","created_at_ms":2},{"id":"p1","conversation_id":"c1","role":"assistant","content":"old","created_at_ms":1}],"next_cursor":{"created_at_ms":1,"prompt_id":"p1"},"has_more":true}`)
	var page model.ConversationPromptPage
	if err := decodeStrict(valid, &page); err != nil || !validPromptPage(valid, page, "c1", nil, 2) {
		t.Fatalf("valid Prompt page rejected: %v / %#v", err, page)
	}
	for _, data := range [][]byte{
		[]byte(`{"conversation_id":"c1","prompts":[{"id":"p1","conversation_id":"c1","role":"user","content":"x","created_at_ms":1,"idempotency_key":"secret"}],"has_more":false}`),
		[]byte(`{"conversation_id":"other","prompts":[{"id":"p1","conversation_id":"other","role":"user","content":"x","created_at_ms":1}],"has_more":false}`),
		[]byte(`{"conversation_id":"c1","prompts":[{"id":"p1","conversation_id":"c1","role":"user","content":"x","created_at_ms":1}],"next_cursor":{"created_at_ms":1,"prompt_id":"wrong"},"has_more":true}`),
		[]byte(`{"conversation_id":"c1","prompts":[{"id":"p1","conversation_id":"c1","role":"user","content":"x","created_at_ms":1}],"next_cursor":{"created_at_ms":1,"prompt_id":"p1","extra":true},"has_more":true}`),
	} {
		var malformed model.ConversationPromptPage
		if err := decodeStrict(data, &malformed); err == nil && validPromptPage(data, malformed, "c1", nil, 2) {
			t.Fatalf("malformed Prompt page accepted: %s", data)
		}
	}
	oversized := []byte(fmt.Sprintf(`{"conversation_id":"c1","prompts":[{"id":"p1","conversation_id":"c1","role":"user","content":%q,"created_at_ms":1}],"has_more":false}`, strings.Repeat("x", maxPromptContentBytes+1)))
	var oversizedPage model.ConversationPromptPage
	if err := decodeStrict(oversized, &oversizedPage); err != nil || validPromptPage(oversized, oversizedPage, "c1", nil, 1) {
		t.Fatal("over-budget Prompt body was accepted")
	}
	aggregate := []byte(fmt.Sprintf(`{"conversation_id":"c1","prompts":[{"id":"p2","conversation_id":"c1","role":"user","content":%q,"created_at_ms":2},{"id":"p1","conversation_id":"c1","role":"assistant","content":%q,"created_at_ms":1}],"has_more":false}`, strings.Repeat("x", maxPromptContentBytes/2+1), strings.Repeat("y", maxPromptContentBytes/2+1)))
	var aggregatePage model.ConversationPromptPage
	if err := decodeStrict(aggregate, &aggregatePage); err != nil || validPromptPage(aggregate, aggregatePage, "c1", nil, 2) {
		t.Fatal("aggregate Prompt content over the page budget was accepted")
	}
	ascending := []byte(`{"conversation_id":"c1","prompts":[{"id":"p1","conversation_id":"c1","role":"user","content":"old","created_at_ms":1},{"id":"p2","conversation_id":"c1","role":"user","content":"new","created_at_ms":2}],"has_more":false}`)
	var ascendingPage model.ConversationPromptPage
	if err := decodeStrict(ascending, &ascendingPage); err != nil || validPromptPage(ascending, ascendingPage, "c1", nil, 2) {
		t.Fatal("unstable Prompt order was accepted")
	}
	before := model.PromptPageCursor{CreatedAtMS: 2, PromptID: "p2"}
	older := []byte(`{"conversation_id":"c1","prompts":[{"id":"p1","conversation_id":"c1","role":"user","content":"old","created_at_ms":1}],"has_more":false}`)
	var olderPage model.ConversationPromptPage
	if err := decodeStrict(older, &olderPage); err != nil || !validPromptPage(older, olderPage, "c1", &before, 1) {
		t.Fatalf("valid exclusive Prompt cursor rejected: %v", err)
	}
	newer := []byte(`{"conversation_id":"c1","prompts":[{"id":"p3","conversation_id":"c1","role":"user","content":"newer","created_at_ms":3}],"has_more":false}`)
	var newerPage model.ConversationPromptPage
	if err := decodeStrict(newer, &newerPage); err != nil || validPromptPage(newer, newerPage, "c1", &before, 1) {
		t.Fatal("Prompt at or above the exclusive cursor was accepted")
	}
}

func TestPromptJSONNumbersUseSafeIntegerBoundary(t *testing.T) {
	valid := []byte(fmt.Sprintf(`{"conversation_id":"c1","prompts":[{"id":"p1","conversation_id":"c1","role":"user","content":"x","created_at_ms":%d}],"next_cursor":{"created_at_ms":%d,"prompt_id":"p1"},"has_more":true}`, maxSafeJSONInteger, maxSafeJSONInteger))
	var page model.ConversationPromptPage
	if err := decodeStrict(valid, &page); err != nil || !validPromptPage(valid, page, "c1", nil, 1) {
		t.Fatalf("JSON-safe Prompt boundary rejected: %v", err)
	}
	unsafe := bytes.ReplaceAll(valid, []byte(fmt.Sprint(maxSafeJSONInteger)), []byte(fmt.Sprint(maxSafeJSONInteger+1)))
	var unsafePage model.ConversationPromptPage
	if err := decodeStrict(unsafe, &unsafePage); err != nil || validPromptPage(unsafe, unsafePage, "c1", nil, 1) {
		t.Fatal("Prompt timestamp above JSON-safe integer accepted")
	}
	unsafeCursor := model.PromptPageCursor{CreatedAtMS: maxSafeJSONInteger + 1, PromptID: "p1"}
	if _, err := (&Client{}).ConversationPrompts(context.Background(), "c1", &unsafeCursor, 1); err == nil {
		t.Fatal("Prompt request cursor above JSON-safe integer accepted")
	}
	owner := model.Owner{Issuer: "https://identity.example", Subject: "account-1", TenantID: "tenant-1"}
	if _, err := (&Client{}).OwnedConversationPrompts(context.Background(), owner, "c1", &unsafeCursor, 1); err == nil {
		t.Fatal("owned Prompt request cursor above JSON-safe integer accepted")
	}
	result := ownedPromptAppendResult{Prompt: model.ConversationPrompt{
		ID: "p1", ConversationID: "c1", Role: "user", Content: "x", CreatedAtMS: maxSafeJSONInteger + 1,
	}, AggregateVersion: 1}
	if validOwnedPromptAppend([]byte(`{"prompt":{"id":"p1","conversation_id":"c1","role":"user","content":"x","created_at_ms":9007199254740992},"aggregate_version":1,"replayed":false}`), result, "c1", "x") {
		t.Fatal("Prompt append timestamp above JSON-safe integer accepted")
	}
	if _, _, _, err := (&Client{}).AppendOwnedPrompt(context.Background(), owner, "c1", "x", "key", maxSafeJSONInteger+1); err == nil {
		t.Fatal("Prompt append expected version above JSON-safe integer accepted")
	}
}

func TestOwnedAggregateVersionsUseSafeIntegerBoundary(t *testing.T) {
	conversation := model.Conversation{
		ID: "conversation-1", Scope: model.ConversationScope{Kind: "global"}, Title: "Shared",
		CreatedAtMS: 1, UpdatedAtMS: 1,
	}
	assertOwnedConversationAggregateBoundary(t, conversation)
	assertOwnedWriteAggregateBoundary(t, conversation)
}

// assertOwnedConversationAggregateBoundary pins the page and detail validators to
// the JSON-safe integer ceiling on the Conversation aggregate version.
func assertOwnedConversationAggregateBoundary(t *testing.T, conversation model.Conversation) {
	t.Helper()
	pageData := []byte(fmt.Sprintf(`{"conversations":[{"conversation":{"id":"conversation-1","scope":{"kind":"global"},"title":"Shared","created_at_ms":1,"updated_at_ms":1},"aggregate_version":%d}],"has_more":false}`, maxSafeJSONInteger))
	page := model.OwnedConversationPage{Conversations: []model.OwnedConversationEntry{{
		Conversation: conversation, AggregateVersion: maxSafeJSONInteger,
	}}}
	if !validOwnedConversationPage(pageData, page, "", 1) {
		t.Fatal("JSON-safe Conversation aggregate boundary rejected")
	}
	unsafePage := bytes.ReplaceAll(pageData, []byte(fmt.Sprint(maxSafeJSONInteger)), []byte(fmt.Sprint(maxSafeJSONInteger+1)))
	page.Conversations[0].AggregateVersion = maxSafeJSONInteger + 1
	if validOwnedConversationPage(unsafePage, page, "", 1) {
		t.Fatal("Conversation aggregate above JSON-safe integer accepted")
	}

	detailData := []byte(fmt.Sprintf(`{"conversation":{"id":"conversation-1","scope":{"kind":"global"},"title":"Shared","created_at_ms":1,"updated_at_ms":1},"aggregate_version":%d}`, maxSafeJSONInteger))
	entry := model.OwnedConversationEntry{Conversation: conversation, AggregateVersion: maxSafeJSONInteger}
	if !validOwnedConversationEntry(detailData, entry) {
		t.Fatal("JSON-safe Conversation detail aggregate boundary rejected")
	}
	entry.AggregateVersion = maxSafeJSONInteger + 1
	if validOwnedConversationEntry(unsafePage, entry) {
		t.Fatal("Conversation detail aggregate above JSON-safe integer accepted")
	}
}

// assertOwnedWriteAggregateBoundary pins the Prompt-append and import validators
// to the JSON-safe integer ceiling on the returned aggregate version.
func assertOwnedWriteAggregateBoundary(t *testing.T, conversation model.Conversation) {
	t.Helper()
	appendData := []byte(fmt.Sprintf(`{"prompt":{"id":"prompt-1","conversation_id":"conversation-1","role":"user","content":"ship it","created_at_ms":1},"aggregate_version":%d,"replayed":false}`, maxSafeJSONInteger))
	appendResult := ownedPromptAppendResult{Prompt: model.ConversationPrompt{
		ID: "prompt-1", ConversationID: "conversation-1", Role: "user", Content: "ship it", CreatedAtMS: 1,
	}, AggregateVersion: maxSafeJSONInteger}
	if !validOwnedPromptAppend(appendData, appendResult, "conversation-1", "ship it") {
		t.Fatal("JSON-safe Prompt append aggregate boundary rejected")
	}
	unsafeAppend := bytes.ReplaceAll(appendData, []byte(fmt.Sprint(maxSafeJSONInteger)), []byte(fmt.Sprint(maxSafeJSONInteger+1)))
	appendResult.AggregateVersion = maxSafeJSONInteger + 1
	if validOwnedPromptAppend(unsafeAppend, appendResult, "conversation-1", "ship it") {
		t.Fatal("Prompt append aggregate above JSON-safe integer accepted")
	}

	importData := []byte(fmt.Sprintf(`{"conversation":{"id":"conversation-1","scope":{"kind":"global"},"title":"Shared","created_at_ms":1,"updated_at_ms":1},"aggregate_version":%d,"imported_prompt_count":0,"replayed":false}`, maxSafeJSONInteger))
	importResult := model.OwnedConversationImportResult{Conversation: conversation, AggregateVersion: maxSafeJSONInteger}
	if !validOwnedConversationImport(importData, importResult, "Shared", 0) {
		t.Fatal("JSON-safe import aggregate boundary rejected")
	}
	unsafeImport := bytes.ReplaceAll(importData, []byte(fmt.Sprint(maxSafeJSONInteger)), []byte(fmt.Sprint(maxSafeJSONInteger+1)))
	importResult.AggregateVersion = maxSafeJSONInteger + 1
	if validOwnedConversationImport(unsafeImport, importResult, "Shared", 0) {
		t.Fatal("import aggregate above JSON-safe integer accepted")
	}
}

func TestOwnedPromptAppendBindsTheExpectedAggregateVersion(t *testing.T) {
	valid := []byte(`{"prompt":{"id":"prompt-1","conversation_id":"conversation-1","role":"user","content":"ship it","created_at_ms":1},"aggregate_version":8,"replayed":false}`)
	result := ownedPromptAppendResult{Prompt: model.ConversationPrompt{
		ID: "prompt-1", ConversationID: "conversation-1", Role: "user", Content: "ship it", CreatedAtMS: 1,
	}, AggregateVersion: 8}
	if !validOwnedPromptAppendForVersion(valid, result, "conversation-1", "ship it", 7) {
		t.Fatal("exactly-next Prompt aggregate version was rejected")
	}

	for _, aggregateVersion := range []uint64{7, 9} {
		mutated := result
		mutated.AggregateVersion = aggregateVersion
		data, err := json.Marshal(mutated)
		if err != nil {
			t.Fatal(err)
		}
		if validOwnedPromptAppendForVersion(data, mutated, "conversation-1", "ship it", 7) {
			t.Fatalf("non-next Prompt aggregate version %d was accepted", aggregateVersion)
		}
	}
	if validOwnedPromptAppendForVersion(valid, result, "conversation-1", "ship it", maxSafeJSONInteger) {
		t.Fatal("JSON-unsafe next Prompt aggregate version was accepted")
	}
}

func TestAppendOwnedPromptRejectsAJumpedAggregateVersionAtTheBridge(t *testing.T) {
	appState := filepath.Join(t.TempDir(), "server-state")
	runtimeState := filepath.Join(t.TempDir(), "runtime-state")
	makeDirectory(t, appState)
	makeDirectory(t, runtimeState)
	executable := filepath.Join(t.TempDir(), "runtime-rpc")
	database := filepath.Join(runtimeState, "hub.sqlite3")
	result := `{"prompt":{"id":"prompt-1","conversation_id":"conversation-1","role":"user","content":"ship it","created_at_ms":1},"aggregate_version":9,"replayed":false}`
	writeFake(t, executable, responseScript(database, result))
	client, err := New(Config{Executable: executable, AppServerStateDir: appState, RuntimeStateDir: runtimeState})
	if err != nil {
		t.Fatal(err)
	}
	owner := model.Owner{Issuer: "https://identity.example", Subject: "account-42", TenantID: "tenant-slate"}
	if _, _, _, err := client.AppendOwnedPrompt(
		context.Background(), owner, "conversation-1", "ship it", "prompt-key", 7,
	); err == nil || err.(*Error).Code != "invalid_runtime_response" {
		t.Fatalf("jumped Prompt aggregate version was accepted: %v", err)
	}
}
