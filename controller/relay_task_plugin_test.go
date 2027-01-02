package controller

import (
	"context"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/QuantumNous/new-api/common"
	"github.com/QuantumNous/new-api/constant"
	"github.com/QuantumNous/new-api/dto"
	"github.com/QuantumNous/new-api/model"
	pluginruntime "github.com/QuantumNous/new-api/pkg/jsplugin"
	"github.com/QuantumNous/new-api/relay"
	relaycommon "github.com/QuantumNous/new-api/relay/common"
	"github.com/QuantumNous/new-api/service"
	"github.com/QuantumNous/new-api/types"
	"github.com/gin-gonic/gin"
	"github.com/glebarez/sqlite"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"gorm.io/driver/mysql"
	"gorm.io/driver/postgres"
	"gorm.io/gorm"
	"gorm.io/gorm/schema"
)

type taskSubmissionTestBilling struct {
	events     *[]string
	settleErr  error
	reserveErr error
	onSettle   func()
	refunds    int
}

func (b *taskSubmissionTestBilling) Settle(int) error {
	*b.events = append(*b.events, "settle")
	if b.onSettle != nil {
		b.onSettle()
	}
	return b.settleErr
}

func (b *taskSubmissionTestBilling) Refund(*gin.Context) {
	*b.events = append(*b.events, "refund")
	b.refunds++
}

func (b *taskSubmissionTestBilling) NeedsRefund() bool        { return b.refunds == 0 }
func (b *taskSubmissionTestBilling) GetPreConsumedQuota() int { return 0 }
func (b *taskSubmissionTestBilling) Reserve(int) error {
	*b.events = append(*b.events, "reserve")
	return b.reserveErr
}

func (b *taskSubmissionTestBilling) ReserveBeforeSubmit(quota int) error { return b.Reserve(quota) }

func TestPresentTaskSubmissionUsesNativePresenterAfterPersistence(t *testing.T) {
	plugin, err := pluginruntime.CompilePlugin(`
export const meta = {apiVersion:1,key:"presenter-test",name:"Presenter",version:"1.0.0",author:{name:"Test"},models:["model"],fetchMode:"per_task",routes:[{method:"POST",path:"/vendor/jobs",type:"submit",decode:"decode",render:"created"}]};
export const native = {decode:function(ctx){return {kind:"submit",model:"model",requestBody:ctx.body.value};},created:function(ctx,task){return {data:{task_id:task.task_id},upstream:task.data};}};
export function buildSubmitRequest(){return {}} export function parseSubmitResponse(){return {taskId:"upstream"}} export function buildQueryRequest(){return {}} export function parseTaskResult(){return {status:"SUCCESS"}}
`, pluginruntime.Options{})
	require.NoError(t, err)
	priceData := types.PriceData{}
	priceData.AddOtherRatio("seconds", 5)
	task := &model.Task{TaskID: "task_public", SubmitTime: 123}
	task.SetData(map[string]any{"task_id": "upstream_private"})
	outcome := &taskSubmissionOutcome{
		Result:    &relay.TaskSubmitResult{},
		Task:      task,
		RelayInfo: &relaycommon.RelayInfo{PriceData: priceData},
	}
	recorder := httptest.NewRecorder()
	c, _ := gin.CreateTestContext(recorder)
	c.Request = httptest.NewRequest(http.MethodPost, "/vendor/jobs", strings.NewReader(`{"model":"model"}`))
	c.Set(pluginruntime.ContextKeyPinnedRoute, pluginruntime.PinnedRoute{Plugin: plugin, Route: plugin.Meta.Routes[0]})
	c.Set(pluginruntime.ContextKeyRouteRequest, pluginruntime.RouteRequestContext{Path: "/vendor/jobs", Method: http.MethodPost, Body: map[string]any{"kind": "json", "value": map[string]any{"model": "model"}}})

	presentTaskSubmission(c, outcome)

	assert.JSONEq(t, `{
		"data":{"task_id":"task_public"},
		"upstream":{"task_id":"upstream_private"}
	}`, recorder.Body.String())
	assert.JSONEq(t, `{"seconds":5}`, recorder.Header().Get("X-New-Api-Other-Ratios"))
}

// The submit presenter may answer with the vendor's status; a native route that
// already relayed the vendor's event stream gets nothing more.
func TestPresentTaskSubmissionHonorsReplyWrapperAndRelayedStreams(t *testing.T) {
	plugin, err := pluginruntime.CompilePlugin(`
export const meta = {apiVersion:1,key:"accepted-test",name:"Accepted",version:"1.0.0",author:{name:"Test"},models:["model"],fetchMode:"per_task",routes:[{method:"POST",path:"/vendor/jobs",type:"submit",decode:"decode",render:"created"}]};
export const native = {decode:function(ctx){return {kind:"submit",model:"model",requestBody:ctx.body.value};},created:function(ctx,task){return {__status:202,__body:{id:task.task_id}};}};
export function buildSubmitRequest(){return {}} export function parseSubmitResponse(){return {taskId:"upstream"}} export function buildQueryRequest(){return {}} export function parseTaskResult(){return {status:"SUCCESS"}}
`, pluginruntime.Options{})
	require.NoError(t, err)
	present := func(recorder *httptest.ResponseRecorder, written bool) {
		c, _ := gin.CreateTestContext(recorder)
		c.Request = httptest.NewRequest(http.MethodPost, "/vendor/jobs", strings.NewReader(`{"model":"model"}`))
		c.Set(pluginruntime.ContextKeyPinnedRoute, pluginruntime.PinnedRoute{Plugin: plugin, Route: plugin.Meta.Routes[0]})
		c.Set(pluginruntime.ContextKeyRouteRequest, pluginruntime.RouteRequestContext{Path: "/vendor/jobs", Method: http.MethodPost, Body: map[string]any{"kind": "json", "value": map[string]any{"model": "model"}}})
		if written {
			_, _ = c.Writer.WriteString("data: {}\n\n")
		}
		presentTaskSubmission(c, &taskSubmissionOutcome{Result: &relay.TaskSubmitResult{}, Task: &model.Task{TaskID: "task_public"}, RelayInfo: &relaycommon.RelayInfo{}})
	}

	accepted := httptest.NewRecorder()
	present(accepted, false)
	assert.Equal(t, http.StatusAccepted, accepted.Code)
	assert.JSONEq(t, `{"id":"task_public"}`, accepted.Body.String())

	streamed := httptest.NewRecorder()
	present(streamed, true)
	assert.Equal(t, "data: {}\n\n", streamed.Body.String())
}

func TestPresentTaskSubmissionFallbackUsesPersistedPublicID(t *testing.T) {
	recorder := httptest.NewRecorder()
	c, _ := gin.CreateTestContext(recorder)
	outcome := &taskSubmissionOutcome{
		Result:    &relay.TaskSubmitResult{},
		Task:      &model.Task{TaskID: "task_persisted", SubmitTime: 456},
		RelayInfo: &relaycommon.RelayInfo{OriginModelName: "video-model"},
	}

	presentTaskSubmission(c, outcome)

	assert.JSONEq(t, `{
		"id":"task_persisted",
		"task_id":"task_persisted",
		"status":"queued",
		"model":"video-model",
		"created_at":456
	}`, recorder.Body.String())
}

func TestPresentTaskSubmissionUsesHostOpenAIVideoCreateReceipt(t *testing.T) {
	recorder := httptest.NewRecorder()
	c, _ := gin.CreateTestContext(recorder)
	c.Set(pluginruntime.ContextKeyPinnedEndpoint, pluginruntime.PinnedEndpoint{
		Protocol:  "openai_video",
		Operation: pluginruntime.HostProtocolOperation{Name: "create"},
	})
	task := &model.Task{
		TaskID:     "task_public",
		Status:     model.TaskStatusSubmitted,
		Progress:   "0%",
		CreatedAt:  456,
		Properties: model.Properties{OriginModelName: "video-model"},
	}
	outcome := &taskSubmissionOutcome{Result: &relay.TaskSubmitResult{}, Task: task, RelayInfo: &relaycommon.RelayInfo{}}

	presentTaskSubmission(c, outcome)

	assert.JSONEq(t, `{"id":"task_public","object":"video","model":"video-model","status":"queued","progress":0,"created_at":456}`, recorder.Body.String())
	assert.NotContains(t, recorder.Body.String(), "task_id")
}

func TestExecuteTaskSubmissionRefundsWhenInsertFails(t *testing.T) {
	events := make([]string, 0, 3)
	database := setupTaskSubmissionDatabase(t, false, &events)
	_ = database
	billing := &taskSubmissionTestBilling{events: &events}
	c := taskSubmissionTestContext()
	info := taskSubmissionRelayInfo(billing)

	outcome, taskErr := executeTaskSubmissionWith(c, info, func(*gin.Context, *relaycommon.RelayInfo) (*relay.TaskSubmitResult, *dto.TaskError) {
		return &relay.TaskSubmitResult{
			UpstreamTaskID: "upstream_private",
			Platform:       constant.TaskPlatform("plugin"),
		}, nil
	})

	assert.Nil(t, outcome)
	require.NotNil(t, taskErr)
	assert.Equal(t, "task_insert_failed", taskErr.Code)
	assert.Equal(t, []string{"reserve", "insert", "refund"}, events)
	assert.Equal(t, 1, billing.refunds)
	assert.False(t, c.Writer.Written())
}

func TestExecuteTaskSubmissionSettlementFailureStaysDurableAndWritesNothing(t *testing.T) {
	events := make([]string, 0, 3)
	database := setupTaskSubmissionDatabase(t, true, &events)
	billing := &taskSubmissionTestBilling{events: &events, settleErr: errors.New("settlement failed")}
	c := taskSubmissionTestContext()
	info := taskSubmissionRelayInfo(billing)

	outcome, taskErr := executeTaskSubmissionWith(c, info, func(*gin.Context, *relaycommon.RelayInfo) (*relay.TaskSubmitResult, *dto.TaskError) {
		return &relay.TaskSubmitResult{
			UpstreamTaskID: "upstream_private",
			Platform:       constant.TaskPlatform("plugin"),
		}, nil
	})

	assert.Nil(t, outcome)
	require.NotNil(t, taskErr)
	assert.Equal(t, "task_billing_settlement_failed", taskErr.Code)
	assert.Equal(t, []string{"reserve", "insert", "settle"}, events)
	assert.Zero(t, billing.refunds)
	var count int64
	require.NoError(t, database.Model(&model.Task{}).Where("task_id = ?", "task_public").Count(&count).Error)
	assert.Equal(t, int64(1), count)
	assert.False(t, c.Writer.Written())
}

func TestExecuteTaskSubmissionPersistsPinnedPluginProvenance(t *testing.T) {
	events := make([]string, 0, 3)
	database := setupTaskSubmissionDatabase(t, true, &events)
	previousLogConsumeEnabled := common.LogConsumeEnabled
	common.LogConsumeEnabled = false
	t.Cleanup(func() { common.LogConsumeEnabled = previousLogConsumeEnabled })

	c := taskSubmissionTestContext()
	c.Set(common.RequestIdKey, "request-public")
	c.Set(pluginruntime.ContextKeyPinnedPlugin, pluginruntime.PinnedPlugin{
		Generation: &pluginruntime.RoutingGeneration{Number: 42},
		Plugin: &pluginruntime.LoadedPlugin{Meta: pluginruntime.Meta{
			Key:        "document-parser",
			Name:       "Document Parser",
			Version:    "1.2.3",
			APIVersion: 1,
			Author: pluginruntime.AuthorMeta{
				Name: "Community Author",
				URL:  "https://plugins.example/author",
			},
		}},
	})
	billing := &taskSubmissionTestBilling{events: &events}
	info := taskSubmissionRelayInfo(billing)

	outcome, taskErr := executeTaskSubmissionWith(c, info, func(*gin.Context, *relaycommon.RelayInfo) (*relay.TaskSubmitResult, *dto.TaskError) {
		return &relay.TaskSubmitResult{
			UpstreamTaskID: "upstream-private",
			Platform:       constant.TaskPlatform("document-parser"),
		}, nil
	})

	require.Nil(t, taskErr)
	require.NotNil(t, outcome)
	require.NotNil(t, outcome.Task.PrivateData.Execution)
	require.NotNil(t, outcome.Task.PrivateData.Execution.TaskPlugin)
	assert.Equal(t, "request-public", outcome.Task.PrivateData.Execution.RequestID)
	assert.Equal(t, "/plugin/submit", outcome.Task.PrivateData.Execution.RequestPath)
	assert.Equal(t, "1.2.3", outcome.Task.PrivateData.Execution.TaskPlugin.Version)
	assert.Equal(t, uint64(42), outcome.Task.PrivateData.Execution.TaskPlugin.Generation)
	require.NotNil(t, outcome.Task.PrivateData.Execution.TaskPlugin.Author)
	assert.Equal(t, "Community Author", outcome.Task.PrivateData.Execution.TaskPlugin.Author.Name)
	assert.Equal(t, "https://plugins.example/author", outcome.Task.PrivateData.Execution.TaskPlugin.Author.URL)

	var stored model.Task
	require.NoError(t, database.Where("task_id = ?", "task_public").First(&stored).Error)
	require.NotNil(t, stored.PrivateData.Execution)
	require.NotNil(t, stored.PrivateData.Execution.TaskPlugin)
	assert.Equal(t, "document-parser", stored.PrivateData.Execution.TaskPlugin.Key)
	require.NotNil(t, stored.PrivateData.Execution.TaskPlugin.Author)
	assert.Equal(t, "Community Author", stored.PrivateData.Execution.TaskPlugin.Author.Name)
	assert.Equal(t, "upstream-private", stored.PrivateData.UpstreamTaskID)
}

// A submit route declaring retainResult: false persists the task row for
// billing but never writes the upstream snapshot for an immediate terminal
// result, while the in-memory task still carries it for the presenter. An
// asynchronous result on the same route is retained because polling and
// retrieval depend on it.
func TestExecuteTaskSubmissionHonorsRouteRetainResult(t *testing.T) {
	retainFalse := false
	for _, tc := range []struct {
		name          string
		immediate     *relaycommon.TaskInfo
		wantDiscarded bool
	}{
		{"immediate success is discarded", &relaycommon.TaskInfo{Status: model.TaskStatusSuccess, Progress: "100%"}, true},
		{"immediate failure is discarded", &relaycommon.TaskInfo{Status: model.TaskStatusFailure, Reason: "rejected"}, true},
		{"asynchronous result is retained", nil, false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			events := make([]string, 0, 3)
			database, _ := openTaskDialectDatabase(t, &model.Task{}, &model.User{}, &model.Channel{})
			previousDB := model.DB
			model.DB = database
			t.Cleanup(func() { model.DB = previousDB })
			previousLogConsumeEnabled := common.LogConsumeEnabled
			common.LogConsumeEnabled = false
			t.Cleanup(func() { common.LogConsumeEnabled = previousLogConsumeEnabled })

			c := taskSubmissionTestContext()
			c.Set(pluginruntime.ContextKeyPinnedRoute, pluginruntime.PinnedRoute{
				Plugin: &pluginruntime.LoadedPlugin{Meta: pluginruntime.Meta{Key: "sync-images"}},
				Route:  pluginruntime.Route{Method: http.MethodPost, Path: "/sync/images", Type: pluginruntime.RouteTypeSubmit, RetainResult: &retainFalse},
			})
			info := taskSubmissionRelayInfo(&taskSubmissionTestBilling{events: &events})
			upstream := []byte(`{"data":[{"url":"https://cdn.example/a.png"}]}`)

			outcome, taskErr := executeTaskSubmissionWith(c, info, func(*gin.Context, *relaycommon.RelayInfo) (*relay.TaskSubmitResult, *dto.TaskError) {
				return &relay.TaskSubmitResult{
					UpstreamTaskID: "task_public",
					Platform:       constant.TaskPlatform("sync-images"),
					TaskData:       upstream,
					Immediate:      tc.immediate,
				}, nil
			})
			require.Nil(t, taskErr)
			require.NotNil(t, outcome)
			assert.JSONEq(t, string(upstream), string(outcome.Task.Data), "presenter keeps the in-memory snapshot")
			assert.Equal(t, tc.wantDiscarded, outcome.Task.PrivateData.ResultDiscarded)
			assert.Equal(t, !tc.wantDiscarded, outcome.Task.ResultRetrievable())

			var stored model.Task
			require.NoError(t, database.Where("task_id = ?", "task_public").First(&stored).Error)
			assert.Equal(t, tc.wantDiscarded, stored.PrivateData.ResultDiscarded)
			var nullCount int64
			require.NoError(t, database.Model(&model.Task{}).Where("task_id = ? AND data IS NULL", "task_public").Count(&nullCount).Error)
			if tc.wantDiscarded {
				assert.Equal(t, int64(1), nullCount, "snapshot column must stay NULL")
				artifacts, err := projectTaskArtifacts(&stored)
				require.NoError(t, err)
				assert.Empty(t, artifacts)
			} else {
				assert.Equal(t, int64(0), nullCount)
				assert.JSONEq(t, string(upstream), string(stored.Data))
			}
			listed := model.TaskGetAllUserTask(1, 0, 10, model.SyncTaskQueryParams{})
			require.Len(t, listed, 1)
			assert.Empty(t, listed[0].Data, "task lists never select the snapshot column")
		})
	}
}

func TestExecuteTaskSubmissionRefundsCancellationBeforeDurableBarrier(t *testing.T) {
	events := make([]string, 0, 2)
	setupTaskSubmissionDatabase(t, true, &events)
	billing := &taskSubmissionTestBilling{events: &events}
	c := taskSubmissionTestContext()
	requestContext, cancel := context.WithCancel(c.Request.Context())
	c.Request = c.Request.WithContext(requestContext)
	info := taskSubmissionRelayInfo(billing)

	outcome, taskErr := executeTaskSubmissionWith(c, info, func(*gin.Context, *relaycommon.RelayInfo) (*relay.TaskSubmitResult, *dto.TaskError) {
		cancel()
		return &relay.TaskSubmitResult{
			UpstreamTaskID: "upstream_private",
			Platform:       constant.TaskPlatform("plugin"),
		}, nil
	})

	assert.Nil(t, outcome)
	require.NotNil(t, taskErr)
	assert.Equal(t, "request_cancelled", taskErr.Code)
	assert.Equal(t, []string{"refund"}, events)
	assert.Equal(t, 1, billing.refunds)
	assert.False(t, c.Writer.Written())
}

func TestExecuteTaskSubmissionDisconnectBeforeUpstreamAcceptanceSkipsSubmitAndRefunds(t *testing.T) {
	events := make([]string, 0, 1)
	setupTaskSubmissionDatabase(t, true, &events)
	billing := &taskSubmissionTestBilling{events: &events}
	c := taskSubmissionTestContext()
	requestContext, cancel := context.WithCancel(c.Request.Context())
	cancel()
	c.Request = c.Request.WithContext(requestContext)
	info := taskSubmissionRelayInfo(billing)
	submitted := false

	outcome, taskErr := executeTaskSubmissionWith(c, info, func(*gin.Context, *relaycommon.RelayInfo) (*relay.TaskSubmitResult, *dto.TaskError) {
		submitted = true
		return nil, nil
	})

	assert.Nil(t, outcome)
	require.NotNil(t, taskErr)
	assert.Equal(t, "request_cancelled", taskErr.Code)
	assert.False(t, submitted)
	assert.Equal(t, []string{"refund"}, events)
	assert.Equal(t, 1, billing.refunds)
	assert.False(t, c.Writer.Written())
}

func TestExecuteTaskSubmissionCallerCancellationDuringSubmitRefundsBeforeDurableBarrier(t *testing.T) {
	events := make([]string, 0, 1)
	setupTaskSubmissionDatabase(t, true, &events)
	billing := &taskSubmissionTestBilling{events: &events}
	c := taskSubmissionTestContext()
	requestContext, cancel := context.WithCancel(c.Request.Context())
	c.Request = c.Request.WithContext(requestContext)
	info := taskSubmissionRelayInfo(billing)
	submitStarted := make(chan struct{})
	done := make(chan struct{})
	var outcome *taskSubmissionOutcome
	var taskErr *dto.TaskError

	go func() {
		defer close(done)
		outcome, taskErr = executeTaskSubmissionWith(c, info, func(c *gin.Context, _ *relaycommon.RelayInfo) (*relay.TaskSubmitResult, *dto.TaskError) {
			close(submitStarted)
			<-c.Request.Context().Done()
			return nil, service.TaskErrorWrapperLocal(c.Request.Context().Err(), "do_request_failed", http.StatusInternalServerError)
		})
	}()
	select {
	case <-submitStarted:
	case <-time.After(2 * time.Second):
		require.FailNow(t, "submission did not start")
	}
	cancel()
	select {
	case <-done:
	case <-time.After(2 * time.Second):
		require.FailNow(t, "submission did not stop after disconnect")
	}

	assert.Nil(t, outcome)
	require.NotNil(t, taskErr)
	assert.Equal(t, "request_cancelled", taskErr.Code)
	assert.Equal(t, []string{"refund"}, events)
	assert.Equal(t, 1, billing.refunds)
	assert.False(t, c.Writer.Written())
}

func TestExecuteTaskSubmissionDisconnectAfterDurableInsertDoesNotRefund(t *testing.T) {
	events := make([]string, 0, 3)
	database := setupTaskSubmissionDatabase(t, true, &events)
	previousLogConsumeEnabled := common.LogConsumeEnabled
	common.LogConsumeEnabled = false
	t.Cleanup(func() { common.LogConsumeEnabled = previousLogConsumeEnabled })
	c := taskSubmissionTestContext()
	requestContext, cancel := context.WithCancel(c.Request.Context())
	c.Request = c.Request.WithContext(requestContext)
	billing := &taskSubmissionTestBilling{
		events:   &events,
		onSettle: cancel,
	}
	info := taskSubmissionRelayInfo(billing)

	outcome, taskErr := executeTaskSubmissionWith(c, info, func(*gin.Context, *relaycommon.RelayInfo) (*relay.TaskSubmitResult, *dto.TaskError) {
		return &relay.TaskSubmitResult{
			UpstreamTaskID: "upstream_private",
			Platform:       constant.TaskPlatform("plugin"),
		}, nil
	})

	require.Nil(t, taskErr)
	require.NotNil(t, outcome)
	assert.Equal(t, "task_public", outcome.Task.TaskID)
	assert.Equal(t, []string{"reserve", "insert", "settle"}, events)
	assert.Zero(t, billing.refunds)
	var count int64
	require.NoError(t, database.Model(&model.Task{}).Where("task_id = ?", "task_public").Count(&count).Error)
	assert.Equal(t, int64(1), count)
	assert.False(t, c.Writer.Written())
}

// setupTaskSubmissionDatabase opens the dialect selected by
// TEST_TASK_DB_DIALECT (SQLite in memory by default) and records every task
// INSERT in events so tests can assert the reserve → insert → settle order.
// Without migrate the task table does not exist and inserts fail.
func setupTaskSubmissionDatabase(t *testing.T, migrate bool, events *[]string) *gorm.DB {
	t.Helper()
	previousDB := model.DB
	var models []any
	if migrate {
		models = append(models, &model.Task{})
	}
	database, _ := openTaskDialectDatabase(t, models...)
	require.NoError(t, database.Callback().Create().Before("gorm:create").Register("test:task-submit-order", func(*gorm.DB) {
		*events = append(*events, "insert")
	}))
	model.DB = database
	t.Cleanup(func() { model.DB = previousDB })
	return database
}

func taskSubmissionTestContext() *gin.Context {
	recorder := httptest.NewRecorder()
	c, _ := gin.CreateTestContext(recorder)
	c.Request = httptest.NewRequest(http.MethodPost, "/plugin/submit", strings.NewReader(`{}`))
	return c
}

func taskSubmissionRelayInfo(billing relaycommon.BillingSettler) *relaycommon.RelayInfo {
	return &relaycommon.RelayInfo{
		UserId:          1,
		UsingGroup:      "default",
		OriginModelName: "plugin-model",
		Billing:         billing,
		TaskRelayInfo: &relaycommon.TaskRelayInfo{
			PublicTaskID:  "task_public",
			LockedChannel: &model.Channel{Id: 1, Type: constant.ChannelTypeTaskPlugin, Name: "plugin"},
		},
		ChannelMeta: &relaycommon.ChannelMeta{ChannelId: 1, ChannelType: constant.ChannelTypeTaskPlugin},
	}
}

// Uses the real submit adaptor, expression evaluator, BillingSession, task row
// and consume log. Set TEST_TASK_DB_DIALECT plus TEST_MYSQL_DSN or
// TEST_POSTGRES_DSN to exercise the same contract on an external test database.
// Unique table prefixes keep the fixture isolated from all existing tables.
// openTaskDialectDatabase opens the engine selected by TEST_TASK_DB_DIALECT
// (default SQLite in memory; MySQL and PostgreSQL through TEST_MYSQL_DSN and
// TEST_POSTGRES_DSN) with a unique table prefix, migrates the given models and
// drops them on cleanup. It logs the engine version so database verification
// runs leave a record.
func openTaskDialectDatabase(t *testing.T, models ...any) (*gorm.DB, common.DatabaseType) {
	t.Helper()
	dialect := common.DatabaseType(os.Getenv("TEST_TASK_DB_DIALECT"))
	var driver gorm.Dialector
	switch dialect {
	case "", common.DatabaseTypeSQLite:
		dialect = common.DatabaseTypeSQLite
		driver = sqlite.Open(":memory:")
	case common.DatabaseTypeMySQL:
		require.NotEmpty(t, os.Getenv("TEST_MYSQL_DSN"))
		driver = mysql.Open(os.Getenv("TEST_MYSQL_DSN"))
	case common.DatabaseTypePostgreSQL:
		require.NotEmpty(t, os.Getenv("TEST_POSTGRES_DSN"))
		driver = postgres.New(postgres.Config{DSN: os.Getenv("TEST_POSTGRES_DSN"), PreferSimpleProtocol: true})
	default:
		t.Fatalf("unsupported test dialect %q", dialect)
	}
	db, err := gorm.Open(driver, &gorm.Config{NamingStrategy: schema.NamingStrategy{TablePrefix: fmt.Sprintf("tsubmit_%d_", time.Now().UnixNano())}})
	require.NoError(t, err)
	sqlDB, err := db.DB()
	require.NoError(t, err)
	sqlDB.SetMaxOpenConns(1)
	t.Cleanup(func() { _ = sqlDB.Close() })
	require.NoError(t, db.AutoMigrate(models...))
	t.Cleanup(func() { require.NoError(t, db.Migrator().DropTable(models...)) })
	var version string
	if dialect == common.DatabaseTypeSQLite {
		require.NoError(t, db.Raw("SELECT sqlite_version()").Scan(&version).Error)
	} else {
		require.NoError(t, db.Raw("SELECT version()").Scan(&version).Error)
	}
	t.Logf("database: %s %s", dialect, version)
	return db, dialect
}

func TestImmediateTaskSettlementDatabase(t *testing.T) {
	db, dialect := openTaskDialectDatabase(t, &model.User{}, &model.Channel{}, &model.Task{}, &model.Log{})
	oldDB, oldLogDB := model.DB, model.LOG_DB
	oldMain, oldLog := common.MainDatabaseType(), common.LogDatabaseType()
	oldRedis, oldMemory, oldBatch, oldConsume, oldExport := common.RedisEnabled, common.MemoryCacheEnabled, common.BatchUpdateEnabled, common.LogConsumeEnabled, common.DataExportEnabled
	model.DB, model.LOG_DB = db, db
	common.SetDatabaseTypes(dialect, dialect)
	common.RedisEnabled, common.MemoryCacheEnabled, common.BatchUpdateEnabled, common.LogConsumeEnabled, common.DataExportEnabled = false, false, false, true, false
	t.Cleanup(func() {
		model.DB, model.LOG_DB = oldDB, oldLogDB
		common.SetDatabaseTypes(oldMain, oldLog)
		common.RedisEnabled, common.MemoryCacheEnabled, common.BatchUpdateEnabled, common.LogConsumeEnabled, common.DataExportEnabled = oldRedis, oldMemory, oldBatch, oldConsume, oldExport
	})

	const expression = `u("units") == 7 ? tier("missing", u("missing") * 1.0) : u("units") == 8 ? tier("invalid", -1.0) : u("units") > 3 ? tier("bulk", u("units") * 0.01) : tier("small", u("units") * 0.01)`
	withTieredBillingConfig(t, map[string]string{"document-model": "tiered_expr"}, map[string]string{"document-model": expression})
	const source = `
export const meta={apiVersion:1,key:"generic-settlement",name:"Generic settlement",version:"1.0.0",author:{name:"Test"},models:["document-model"],fetchMode:"per_task",usageSchema:{units:{type:"number",unit:"count"}}};
export function buildSubmitRequest(ctx){return {url:ctx.baseUrl+"/compile",body:ctx.requestBody};}
export function parseSubmitResponse(ctx,resp){return {taskId:"vendor-job",taskData:resp.body,immediate:{status:resp.body.status,reason:"provider rejected job"}};}
export function extractUsage(){return {units:4};}
export function extractUsageOnComplete(ctx,result,body){return body.usage;}
export function parseTaskResult(){throw new Error("completed submissions must not poll");}
export function buildQueryRequest(){throw new Error("completed submissions must not poll");}
`
	plugin, err := pluginruntime.CompilePlugin(source, pluginruntime.Options{})
	require.NoError(t, err)
	for index, tc := range []struct {
		name, status string
		actual       any
		count        float64
	}{
		{"partial", "SUCCESS", 2, 2}, {"zero", "SUCCESS", 0, 0}, {"larger", "SUCCESS", 6, 6},
		{"invalid usage", "SUCCESS", -1, 4}, {"expression failure", "SUCCESS", 7, 4}, {"negative result", "SUCCESS", 8, 4}, {"missing usage", "SUCCESS", nil, 4}, {"failed", "FAILURE", 9, 0},
	} {
		t.Run(tc.name, func(t *testing.T) {
			server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				w.Header().Set("Content-Type", "application/json")
				body := map[string]any{"status": tc.status}
				if tc.actual != nil {
					body["usage"] = map[string]any{"units": tc.actual}
				}
				encoded, err := common.Marshal(body)
				if err != nil {
					panic(err)
				}
				_, _ = w.Write(encoded)
			}))
			defer server.Close()
			initial := int(20 * common.QuotaPerUnit)
			user := model.User{Username: fmt.Sprintf("task_user_%d", index), AffCode: fmt.Sprintf("task_aff_%d", index), Quota: initial}
			require.NoError(t, db.Create(&user).Error)
			ch := model.Channel{Name: "test provider", Type: constant.ChannelTypeTaskPlugin}
			require.NoError(t, db.Create(&ch).Error)
			c := taskSubmissionTestContext()
			c.Set("group", "default")
			c.Set("username", user.Username)
			c.Set("task_request", map[string]any{"model": "document-model"})
			c.Set(pluginruntime.ContextKeyPinnedPlugin, pluginruntime.PinnedPlugin{Plugin: plugin})
			common.SetContextKey(c, constant.ContextKeyOriginalModel, "document-model")
			common.SetContextKey(c, constant.ContextKeyChannelBaseUrl, server.URL)
			common.SetContextKey(c, constant.ContextKeyChannelId, ch.Id)
			common.SetContextKey(c, constant.ContextKeyChannelType, ch.Type)
			info := taskSubmissionRelayInfo(nil)
			info.UserId = user.Id
			info.OriginModelName = "document-model"
			info.UserGroup = "default"
			info.UsingGroup = "default"
			info.IsPlayground = true
			info.UserSetting.BillingPreference = "wallet_only"
			info.PublicTaskID = model.GenerateTaskID()
			channelURL := server.URL
			lockedChannel := ch
			lockedChannel.BaseURL = &channelURL
			info.LockedChannel = &lockedChannel
			outcome, taskErr := executeTaskSubmission(c, info)
			require.Nil(t, taskErr)
			require.NotNil(t, outcome)
			want := common.QuotaRound(tc.count * 0.01 * common.QuotaPerUnit)
			assert.Equal(t, want, outcome.Result.Quota)
			assert.Equal(t, want, info.PriceData.Quota)
			var stored model.Task
			require.NoError(t, db.Where("task_id = ?", info.PublicTaskID).First(&stored).Error)
			assert.Equal(t, want, stored.Quota)
			assert.Equal(t, model.TaskStatus(tc.status), stored.Status)
			assert.Positive(t, stored.FinishTime)
			require.NotNil(t, stored.PrivateData.Submission)
			assert.Equal(t, model.TaskSubmissionCompleted, stored.PrivateData.Submission.Status)
			var taskCount int64
			require.NoError(t, db.Model(&model.Task{}).Where("task_id = ?", info.PublicTaskID).Count(&taskCount).Error)
			assert.Equal(t, int64(1), taskCount, "即时完成必须更新原待提交任务，不能另插入一条")
			assert.Equal(t, float64(4), info.TieredBillingSnapshot.EstimatedQuotaBeforeGroup/(0.01*common.QuotaPerUnit))
			if tc.status == "SUCCESS" {
				assert.Equal(t, tc.count, stored.PrivateData.BillingContext.TieredSnapshot.UsageFacts["units"])
			}
			var updated model.User
			require.NoError(t, db.First(&updated, user.Id).Error)
			assert.Equal(t, initial-want, updated.Quota)
			assert.Equal(t, want, updated.UsedQuota)
			var logs []model.Log
			require.NoError(t, db.Where("user_id = ?", user.Id).Find(&logs).Error)
			require.Len(t, logs, 1)
			assert.Equal(t, want, logs[0].Quota)
			var other map[string]any
			require.NoError(t, common.UnmarshalJsonStr(logs[0].Other, &other))
			if tc.status == "SUCCESS" {
				assert.Equal(t, tc.count, other["usage_facts"].(map[string]any)["units"])
			}
			assert.False(t, c.Writer.Written(), "presentation must follow persistence and settlement")
			require.NoError(t, info.Billing.Settle(want))
			info.Billing.Refund(c)
			require.NoError(t, db.First(&updated, user.Id).Error)
			assert.Equal(t, initial-want, updated.Quota, "terminal settlement is idempotent")
		})
	}
}

func TestAcceptedSubmitStreamNeverRetries(t *testing.T) {
	c := taskSubmissionTestContext()
	assert.Equal(t, service.PolicyDecision{Action: "stop", Reason: "task_accepted", Source: "system"}, decideTaskRetry(c, &dto.TaskError{StatusCode: 502, LocalError: true, NoRetry: true}, 3))
}

// Local task rejections carry a message but no cause; the response and the
// decision record must still be produced.
func TestRespondTaskSubmissionErrorWithoutCause(t *testing.T) {
	previousErrorLog := constant.ErrorLogEnabled
	constant.ErrorLogEnabled = false
	t.Cleanup(func() { constant.ErrorLogEnabled = previousErrorLog })
	c := taskSubmissionTestContext()
	taskErr := &dto.TaskError{Code: "get_channel_failed", Message: "no channel", StatusCode: http.StatusServiceUnavailable, LocalError: true}
	require.NotPanics(t, func() { respondTaskSubmissionError(c, taskErr) })
	assert.Equal(t, http.StatusServiceUnavailable, c.Writer.Status())
	events := service.RequestPolicy(c).Events()
	require.Len(t, events, 1)
	assert.Equal(t, service.PolicyDecision{Action: "stop", Reason: "request_failed", Source: "system"}, events[0].Decision)
	assert.Equal(t, http.StatusServiceUnavailable, events[0].Status)
	assert.Equal(t, service.PolicyDecision{Action: "stop", Reason: "local_rejection", Source: "system"}, decideTaskRetry(c, &dto.TaskError{StatusCode: http.StatusForbidden, LocalError: true, Message: "billing"}, 2), "local errors stop once the status rules do not force a retry")
}

func TestRespondTaskSubmissionErrorSanitizesUpstreamQuota(t *testing.T) {
	t.Run("upstream quota error is replaced with unavailable message and normalized code", func(t *testing.T) {
		recorder := httptest.NewRecorder()
		c, _ := gin.CreateTestContext(recorder)
		c.Request = httptest.NewRequest(http.MethodPost, "/v1/videos", nil)
		upstreamErr := &dto.TaskError{
			Code:       "insufficient_user_quota",
			Message:    `{"error":{"code":"insufficient_user_quota","message":"用户余额不足，请充值后重试"}}`,
			StatusCode: http.StatusForbidden,
			LocalError: false,
		}
		respondTaskSubmissionError(c, upstreamErr)
		body := recorder.Body.String()
		assert.Equal(t, http.StatusForbidden, recorder.Code)
		assert.Contains(t, body, service.UpstreamUnavailablePublicMessage)
		assert.Contains(t, body, `"code":"fail_to_fetch_task"`)
		for _, forbidden := range []string{"用户", "余额", "充值", "insufficient_user_quota"} {
			assert.NotContains(t, body, forbidden)
		}
	})

	t.Run("local quota rejection is preserved", func(t *testing.T) {
		recorder := httptest.NewRecorder()
		c, _ := gin.CreateTestContext(recorder)
		c.Request = httptest.NewRequest(http.MethodPost, "/v1/videos", nil)
		localErr := &dto.TaskError{
			Code:       "insufficient_user_quota",
			Message:    "insufficient quota for adjusted task cost",
			StatusCode: http.StatusForbidden,
			LocalError: true,
		}
		respondTaskSubmissionError(c, localErr)
		body := recorder.Body.String()
		assert.Equal(t, http.StatusForbidden, recorder.Code)
		assert.Contains(t, body, `"code":"insufficient_user_quota"`)
		assert.Contains(t, body, "insufficient quota for adjusted task cost")
	})
}

func TestDefinitiveSubmissionRejectionClassification(t *testing.T) {
	for _, status := range []int{http.StatusBadRequest, http.StatusUnauthorized, http.StatusConflict} {
		assert.True(t, isDefinitiveSubmissionRejection(&dto.TaskError{StatusCode: status}), "status %d", status)
	}
	for _, status := range []int{http.StatusRequestTimeout, http.StatusTooManyRequests, http.StatusBadGateway, http.StatusServiceUnavailable} {
		assert.False(t, isDefinitiveSubmissionRejection(&dto.TaskError{StatusCode: status}), "status %d", status)
	}
	assert.False(t, isDefinitiveSubmissionRejection(&dto.TaskError{StatusCode: http.StatusBadRequest, LocalError: true}))
	assert.False(t, isDefinitiveSubmissionRejection(nil))
}

func TestPendingSubmissionRecoverySelection(t *testing.T) {
	events := make([]string, 0)
	setupTaskSubmissionDatabase(t, true, &events)
	now := time.Now().UnixMilli()
	for _, task := range []*model.Task{
		{TaskID: "pending", Status: model.TaskStatusNotStart, PrivateData: model.TaskPrivateData{Submission: &model.TaskSubmissionState{Status: model.TaskSubmissionPending, UpdatedAt: now}}},
		{TaskID: "active-recovering", Status: model.TaskStatusSubmitted, PrivateData: model.TaskPrivateData{Submission: &model.TaskSubmissionState{Status: model.TaskSubmissionRecovering, UpdatedAt: now}}},
		{TaskID: "stale-recovering", Status: model.TaskStatusSubmitted, PrivateData: model.TaskPrivateData{Submission: &model.TaskSubmissionState{Status: model.TaskSubmissionRecovering, UpdatedAt: now - int64(6*time.Minute/time.Millisecond)}}},
		{TaskID: "failed", Status: model.TaskStatusFailure, PrivateData: model.TaskPrivateData{Submission: &model.TaskSubmissionState{Status: model.TaskSubmissionPending, UpdatedAt: now}}},
		{TaskID: "cancelled", Status: model.TaskStatusFailure, CanvasCancelReason: "cancelled", PrivateData: model.TaskPrivateData{Submission: &model.TaskSubmissionState{Status: model.TaskSubmissionPending, UpdatedAt: now}}},
		{TaskID: "completed-submission", Status: model.TaskStatusSubmitted, PrivateData: model.TaskPrivateData{Submission: &model.TaskSubmissionState{Status: model.TaskSubmissionCompleted, UpdatedAt: now}}},
	} {
		require.NoError(t, model.DB.Create(task).Error)
	}

	tasks, err := model.GetPendingSubmissionTasks(100)
	require.NoError(t, err)
	ids := make(map[string]bool, len(tasks))
	for _, task := range tasks {
		ids[task.TaskID] = true
	}
	assert.True(t, ids["pending"])
	assert.True(t, ids["stale-recovering"])
	assert.False(t, ids["active-recovering"])
	assert.False(t, ids["failed"])
	assert.False(t, ids["cancelled"])
	assert.False(t, ids["completed-submission"])
}

func TestExecuteTaskSubmissionRefundsWhenFinalReserveFails(t *testing.T) {
	events := []string{}
	setupTaskSubmissionDatabase(t, true, &events)
	billing := &taskSubmissionTestBilling{events: &events, reserveErr: errors.New("insufficient funds")}
	c := taskSubmissionTestContext()
	info := taskSubmissionRelayInfo(billing)
	outcome, taskErr := executeTaskSubmissionWith(c, info, func(*gin.Context, *relaycommon.RelayInfo) (*relay.TaskSubmitResult, *dto.TaskError) {
		return &relay.TaskSubmitResult{Platform: "plugin", Quota: 600, Immediate: &relaycommon.TaskInfo{Status: "SUCCESS"}}, nil
	})
	require.Nil(t, outcome)
	require.NotNil(t, taskErr)
	assert.Equal(t, http.StatusForbidden, taskErr.StatusCode)
	assert.Equal(t, []string{"reserve", "refund"}, events)
	assert.Equal(t, 1, billing.refunds)
	assert.False(t, c.Writer.Written())
}

type taskSubmissionSettlementRecorder struct {
	relaycommon.BillingSettler
	settlements []int
}

func (b *taskSubmissionSettlementRecorder) Settle(quota int) error {
	b.settlements = append(b.settlements, quota)
	return b.BillingSettler.Settle(quota)
}

func setupTaskSubmissionBillingDatabase(t *testing.T) *gorm.DB {
	t.Helper()
	db, dialect := openTaskDialectDatabase(t, &model.User{}, &model.Channel{}, &model.Task{}, &model.Log{})
	oldDB, oldLogDB := model.DB, model.LOG_DB
	oldMain, oldLog := common.MainDatabaseType(), common.LogDatabaseType()
	oldRedis, oldMemory, oldBatch := common.RedisEnabled, common.MemoryCacheEnabled, common.BatchUpdateEnabled
	model.DB, model.LOG_DB = db, db
	common.SetDatabaseTypes(dialect, dialect)
	common.RedisEnabled, common.MemoryCacheEnabled, common.BatchUpdateEnabled = false, false, false
	t.Cleanup(func() {
		model.DB, model.LOG_DB = oldDB, oldLogDB
		common.SetDatabaseTypes(oldMain, oldLog)
		common.RedisEnabled, common.MemoryCacheEnabled, common.BatchUpdateEnabled = oldRedis, oldMemory, oldBatch
	})
	return db
}

const syntheticUpstream524 = `{"status":524,"error_code":524,"error_name":"origin_response_timeout","ray_id":"synthetic-edge-ray"}`

func TestTaskSubmissionUpstream524Refund(t *testing.T) {
	db := setupTaskSubmissionBillingDatabase(t)
	oldRetries := common.RetryTimes
	common.RetryTimes = 2
	t.Cleanup(func() { common.RetryTimes = oldRetries })

	const modelName = "synthetic-timeout-model"
	withTieredBillingConfig(t, map[string]string{modelName: "tiered_expr"}, map[string]string{modelName: `u("units") * 0.01`})
	plugin, err := pluginruntime.CompilePlugin(`
export const meta={apiVersion:1,key:"timeout-test",name:"Timeout test",version:"1.0.0",author:{name:"Test"},models:["synthetic-timeout-model"],fetchMode:"per_task",usageSchema:{units:{type:"number",unit:"count"}}};
export function buildSubmitRequest(ctx){return {url:ctx.baseUrl+"/jobs",body:ctx.requestBody};}
export function extractUsage(){return {units:1};}
export function parseSubmitResponse(){throw new Error("unexpected success response");}
export function buildQueryRequest(){throw new Error("failed submissions must not poll");}
export function parseTaskResult(){throw new Error("failed submissions must not poll");}
`, pluginruntime.Options{})
	require.NoError(t, err)
	ch := model.Channel{Name: "synthetic timeout provider", Type: constant.ChannelTypeTaskPlugin}
	require.NoError(t, db.Create(&ch).Error)

	for index, tc := range []struct {
		name           string
		status         int
		body           string
		truncated      bool
		storedUpstream string
		local          bool
		recoveryClaim  bool
		fundingFailure bool
		wantRefund     bool
		wantErrorCode  string
		wantRequests   int
	}{
		{name: "complete empty response", status: 524, wantRefund: true},
		{name: "gateway timeout without evidence", status: 524, body: "<html>Origin timed out</html>", wantRefund: true},
		{name: "structured edge timeout", status: 524, body: syntheticUpstream524, wantRefund: true},
		{name: "truncated gateway response", status: 524, body: syntheticUpstream524, truncated: true, wantErrorCode: "read_response_body_failed"},
		{name: "oversized gateway response", status: 524, body: strings.Repeat("x", pluginruntime.MaxRejectedBodyBytes+1), wantErrorCode: "read_response_body_failed"},
		{name: "explicitly zero usage", status: 524, body: `{"usage":{"credits":0},"billing":{"amount":"0.00"},"charged":false}`, wantRefund: true},
		{name: "persisted upstream ID", status: 524, storedUpstream: "vendor-job"},
		{name: "accepted response", status: 524, body: `{"data":{"status":"accepted"}}`},
		{name: "upstream ID in response", status: 524, body: `{"data":{"task_id":"vendor-job"}}`},
		{name: "reported usage", status: 524, body: `{"usage":{"credits":6}}`},
		{name: "already charged message", status: 524, body: `{"error":{"message":"The request was already charged by the upstream"}}`},
		{name: "accepted task text", status: 524, body: "task accepted"},
		{name: "fractional charge text", status: 524, body: "charged $0.25"},
		{name: "Chinese task acceptance", status: 524, body: "任务已受理"},
		{name: "Chinese charged text", status: 524, body: "已扣费"},
		{name: "Chinese payment deduction", status: 524, body: "已扣款"},
		{name: "Chinese no charge", status: 524, body: "未扣费", wantRefund: true},
		{name: "Chinese no task acceptance", status: 524, body: "未受理", wantRefund: true},
		{name: "zero charge text", status: 524, body: "charged: 0.00", wantRefund: true},
		{name: "gateway connection accepted", status: 524, body: "The origin connection was accepted, but the request timed out", wantRefund: true},
		{name: "gateway timeout 504 without evidence", status: http.StatusGatewayTimeout, wantRefund: true},
		{name: "408 request timeout without evidence", status: http.StatusRequestTimeout, body: `{"error":{"code":"request_timeout"}}`, wantRefund: true},
		{name: "500 request_failed without evidence", status: http.StatusInternalServerError, body: `{"error":{"code":"request_failed","message":"本次请求未完成"}}`, wantRefund: true, wantRequests: common.RetryTimes + 1},
		{name: "503 import_busy without evidence", status: http.StatusServiceUnavailable, body: `{"error":{"code":"import_busy","message":"素材导入繁忙，请稍后使用原订单号重试"}}`, wantRefund: true, wantRequests: common.RetryTimes + 1},
		{name: "503 cpu overloaded without evidence", status: http.StatusServiceUnavailable, body: `{"error":{"code":"service_unavailable","message":"system cpu overloaded (current: 94.4%, threshold: 90%)"}}`, wantRefund: true, wantRequests: common.RetryTimes + 1},
		{name: "502 html bad gateway without evidence", status: http.StatusBadGateway, body: `<html><head><title>502 Bad Gateway</title></head></html>`, wantRefund: true, wantRequests: common.RetryTimes + 1},
		{name: "429 rate limited without evidence", status: http.StatusTooManyRequests, body: `{"error":{"code":"rate_limit_exceeded","message":"too many requests"}}`, wantRefund: true, wantRequests: common.RetryTimes + 1},
		{name: "500 upstream ID in response", status: http.StatusInternalServerError, body: `{"data":{"task_id":"vendor-job"}}`},
		{name: "500 truncated response", status: http.StatusInternalServerError, body: `{"error":{"code":"request_failed"}}`, truncated: true, wantErrorCode: "read_response_body_failed"},
		{name: "local 524", status: 524, local: true},
		{name: "recovery already owns the reservation", status: 524, body: syntheticUpstream524, recoveryClaim: true},
		{name: "wallet refund fails", status: 524, body: syntheticUpstream524, fundingFailure: true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			var requests atomic.Int32
			server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				requests.Add(1)
				assert.Equal(t, http.MethodPost, r.Method)
				assert.Equal(t, "/jobs", r.URL.Path)
				if tc.truncated {
					w.Header().Set("Content-Length", fmt.Sprint(len(tc.body)+1))
				}
				w.WriteHeader(tc.status)
				_, _ = w.Write([]byte(tc.body))
			}))
			defer server.Close()

			const initialQuota, usedQuota = 100000, 1200
			user := model.User{Username: fmt.Sprintf("timeout_%d", index), AffCode: fmt.Sprintf("timeout_%d", index), Quota: initialQuota, UsedQuota: usedQuota}
			require.NoError(t, db.Create(&user).Error)
			c := taskSubmissionTestContext()
			c.Set("group", "default")
			c.Set("task_request", map[string]any{"model": modelName})
			c.Set(pluginruntime.ContextKeyPinnedPlugin, pluginruntime.PinnedPlugin{Plugin: plugin})
			common.SetContextKey(c, constant.ContextKeyOriginalModel, modelName)
			common.SetContextKey(c, constant.ContextKeyChannelBaseUrl, server.URL)
			common.SetContextKey(c, constant.ContextKeyChannelId, ch.Id)
			common.SetContextKey(c, constant.ContextKeyChannelType, ch.Type)
			info := taskSubmissionRelayInfo(nil)
			info.UserId = user.Id
			info.OriginModelName = modelName
			info.UserGroup = "default"
			info.IsPlayground = true
			info.UserSetting.BillingPreference = "wallet_only"
			info.PublicTaskID = model.GenerateTaskID()
			channelURL := server.URL
			lockedChannel := ch
			lockedChannel.BaseURL = &channelURL
			info.LockedChannel = &lockedChannel
			var billing taskSubmissionSettlementRecorder
			var reserved int
			var walletUpdateRejected bool
			var recoveryVersion int64
			wantErrorCode := tc.wantErrorCode
			if wantErrorCode == "" {
				wantErrorCode = "fail_to_fetch_task"
			}
			outcome, taskErr := executeTaskSubmissionWith(c, info, func(c *gin.Context, info *relaycommon.RelayInfo) (*relay.TaskSubmitResult, *dto.TaskError) {
				result, taskErr := relay.RelayTaskSubmit(c, info)
				require.NotNil(t, taskErr)
				require.Equal(t, wantErrorCode, taskErr.Code)
				require.Equal(t, tc.status, taskErr.StatusCode)
				require.False(t, taskErr.LocalError)
				require.NotNil(t, info.Billing)
				reserved = info.Billing.GetPreConsumedQuota()
				require.Positive(t, reserved)
				var debited model.User
				require.NoError(t, db.First(&debited, user.Id).Error)
				require.Equal(t, initialQuota-reserved, debited.Quota)
				if tc.storedUpstream != "" {
					pending, ok := pendingSubmissionFromContext(c)
					require.True(t, ok)
					pending.PrivateData.UpstreamTaskID = tc.storedUpstream
					require.NoError(t, db.Save(pending).Error)
				}
				if tc.recoveryClaim {
					var stale model.Task
					require.NoError(t, db.Where("task_id = ?", info.PublicTaskID).First(&stale).Error)
					stale.PrivateData.Submission.UpdatedAt = time.Now().Add(-10 * time.Minute).UnixMilli()
					require.NoError(t, db.Save(&stale).Error)
					claimed, ok, err := claimPendingSubmission(stale.ID)
					require.NoError(t, err)
					require.True(t, ok)
					recoveryVersion = claimed.PrivateData.Submission.UpdatedAt
				}
				if tc.fundingFailure {
					const callback = "test:wallet-refund-failure"
					require.NoError(t, db.Callback().Update().Before("gorm:update").Register(callback, func(tx *gorm.DB) {
						if tx.Statement.Schema != nil && tx.Statement.Schema.Name == "User" && !walletUpdateRejected {
							walletUpdateRejected = true
							_ = tx.AddError(errors.New("synthetic wallet update failure"))
						}
					}))
					t.Cleanup(func() { require.NoError(t, db.Callback().Update().Remove(callback)) })
				}
				if tc.local {
					taskErr = service.TaskErrorWrapperLocal(errors.New("local timeout"), taskErr.Code, taskErr.StatusCode)
				}
				if billing.BillingSettler == nil {
					billing.BillingSettler = info.Billing
					info.Billing = &billing
				}
				return result, taskErr
			})
			require.Nil(t, outcome)
			require.NotNil(t, taskErr)
			assert.Equal(t, tc.status, taskErr.StatusCode)
			assert.Equal(t, wantErrorCode, taskErr.Code)
			if tc.wantErrorCode == "read_response_body_failed" || tc.name == "500 upstream ID in response" {
				assert.True(t, taskErr.NoRetry)
			}
			wantRequests := tc.wantRequests
			if wantRequests == 0 {
				wantRequests = 1
			}
			assert.EqualValues(t, wantRequests, requests.Load())

			var stored model.Task
			require.NoError(t, db.Where("task_id = ?", info.PublicTaskID).First(&stored).Error)
			var updated model.User
			require.NoError(t, db.First(&updated, user.Id).Error)
			assert.Equal(t, usedQuota, updated.UsedQuota)
			require.NotNil(t, stored.PrivateData.Submission)
			if tc.recoveryClaim {
				assert.Equal(t, model.TaskStatus(model.TaskStatusNotStart), stored.Status)
				assert.Equal(t, model.TaskSubmissionRecovering, stored.PrivateData.Submission.Status)
				assert.Equal(t, recoveryVersion, stored.PrivateData.Submission.UpdatedAt)
				assert.Equal(t, reserved, stored.Quota)
				assert.Equal(t, initialQuota-reserved, updated.Quota)
				assert.Empty(t, billing.settlements)
				return
			}
			assert.Equal(t, model.TaskStatus(model.TaskStatusFailure), stored.Status)
			assert.Equal(t, "100%", stored.Progress)
			assert.Positive(t, stored.FinishTime)
			assert.Equal(t, tc.storedUpstream, stored.PrivateData.UpstreamTaskID)
			for _, pending := range model.GetAllUnFinishSyncTasks(100) {
				assert.NotEqual(t, stored.ID, pending.ID, "a failed submission must not be polled")
			}

			switch {
			case tc.wantRefund:
				assert.Equal(t, taskSubmissionOutcomeRefundedNotAccepted, c.Writer.Header().Get(taskSubmissionOutcomeHeader))
				assert.Zero(t, stored.Quota)
				assert.Equal(t, model.TaskSubmissionFailed, stored.PrivateData.Submission.Status)
				assert.Equal(t, []int{0}, billing.settlements)
				refunded, err := service.RefundNeedsReviewTask(t.Context(), stored.TaskID, "duplicate refund")
				assert.ErrorIs(t, err, service.ErrNeedsReviewTaskInvalid)
				assert.Zero(t, refunded)
				require.NoError(t, db.First(&updated, user.Id).Error)
				assert.Equal(t, initialQuota, updated.Quota)
			case tc.fundingFailure:
				assert.Empty(t, c.Writer.Header().Get(taskSubmissionOutcomeHeader))
				assert.True(t, walletUpdateRejected)
				assert.Equal(t, []int{0}, billing.settlements)
				assert.Equal(t, model.TaskSubmissionNeedsReview, stored.PrivateData.Submission.Status)
				assert.Equal(t, reserved, stored.Quota)
				assert.Equal(t, initialQuota-reserved, updated.Quota)
				refunded, err := service.RefundNeedsReviewTask(t.Context(), stored.TaskID, "wallet recovered")
				require.NoError(t, err)
				assert.Equal(t, reserved, refunded)
				_, err = service.RefundNeedsReviewTask(t.Context(), stored.TaskID, "duplicate refund")
				assert.ErrorIs(t, err, service.ErrNeedsReviewTaskInvalid)
				require.NoError(t, db.First(&updated, user.Id).Error)
				assert.Equal(t, initialQuota, updated.Quota)
				assert.Equal(t, usedQuota, updated.UsedQuota)
			default:
				assert.Empty(t, c.Writer.Header().Get(taskSubmissionOutcomeHeader))
				assert.Equal(t, reserved, stored.Quota)
				assert.Equal(t, model.TaskSubmissionNeedsReview, stored.PrivateData.Submission.Status)
				assert.Empty(t, billing.settlements)
				assert.Equal(t, initialQuota-reserved, updated.Quota)
			}
		})
	}

	for _, tc := range []struct {
		name        string
		code        string
		cause       error
		settleErr   error
		wantSettle  bool
		wantOutcome string
	}{
		{name: "complete response without a persisted task", code: "fail_to_fetch_task", cause: errors.New(syntheticUpstream524), wantSettle: true, wantOutcome: taskSubmissionOutcomeRefundedNotAccepted},
		{name: "refund fails without a persisted task", code: "fail_to_fetch_task", cause: errors.New(syntheticUpstream524), settleErr: errors.New("synthetic refund failure"), wantSettle: true},
		{name: "incomplete response without a persisted task", code: "read_response_body_failed", cause: io.ErrUnexpectedEOF},
	} {
		t.Run(tc.name, func(t *testing.T) {
			var events []string
			billing := &taskSubmissionTestBilling{events: &events, settleErr: tc.settleErr}
			settlement := &taskSubmissionSettlementRecorder{BillingSettler: billing}
			info := taskSubmissionRelayInfo(settlement)
			info.IsPlayground = true
			info.PublicTaskID = model.GenerateTaskID()
			var attempts int
			c := taskSubmissionTestContext()
			outcome, taskErr := executeTaskSubmissionWith(c, info, func(*gin.Context, *relaycommon.RelayInfo) (*relay.TaskSubmitResult, *dto.TaskError) {
				attempts++
				upstreamErr := service.TaskErrorWrapper(tc.cause, tc.code, 524)
				upstreamErr.NoRetry = tc.code == "read_response_body_failed"
				return nil, upstreamErr
			})
			require.Nil(t, outcome)
			require.NotNil(t, taskErr)
			assert.Equal(t, tc.code, taskErr.Code)
			assert.Equal(t, 524, taskErr.StatusCode)
			assert.Equal(t, 1, attempts)
			assert.Zero(t, billing.refunds)
			if tc.wantSettle {
				assert.Equal(t, []int{0}, settlement.settlements)
			} else {
				assert.Empty(t, settlement.settlements)
			}
			assert.Equal(t, tc.wantOutcome, c.Writer.Header().Get(taskSubmissionOutcomeHeader))
			var taskCount int64
			require.NoError(t, db.Model(&model.Task{}).Where("task_id = ?", info.PublicTaskID).Count(&taskCount).Error)
			assert.Zero(t, taskCount)
		})
	}
}

func TestRecoveredSubmissionTimeoutRefund(t *testing.T) {
	db := setupTaskSubmissionBillingDatabase(t)
	const initialQuota, reserved, usedQuota = 100000, 2500, 1200
	ch := model.Channel{Name: "synthetic recovery provider", Type: constant.ChannelTypeTaskPlugin, UsedQuota: usedQuota}
	require.NoError(t, db.Create(&ch).Error)
	for index, tc := range []struct {
		name           string
		status         int
		body           string
		expiredClaim   bool
		wantSubmission string
		wantBalance    int
		wantTaskQuota  int
	}{
		{"proven timeout refunds once", 524, syntheticUpstream524, false, model.TaskSubmissionFailed, initialQuota, 0},
		{"upstream acceptance keeps reservation", 524, `{"data":{"task_id":"vendor-job"}}`, false, model.TaskSubmissionNeedsReview, initialQuota - reserved, reserved},
		{"an expired claim cannot refund", 524, syntheticUpstream524, true, model.TaskSubmissionRecovering, initialQuota - reserved, reserved},
		{"proven 503 import_busy refunds once", http.StatusServiceUnavailable, `{"error":{"code":"import_busy","message":"素材导入繁忙，请稍后使用原订单号重试"}}`, false, model.TaskSubmissionFailed, initialQuota, 0},
		{"500 upstream acceptance keeps reservation", http.StatusInternalServerError, `{"data":{"task_id":"vendor-job"}}`, false, model.TaskSubmissionNeedsReview, initialQuota - reserved, reserved},
	} {
		t.Run(tc.name, func(t *testing.T) {
			user := model.User{Username: fmt.Sprintf("recovery_%d", index), AffCode: fmt.Sprintf("recovery_%d", index), Quota: initialQuota - reserved, UsedQuota: usedQuota}
			require.NoError(t, db.Create(&user).Error)
			task := &model.Task{
				TaskID:    model.GenerateTaskID(),
				UserId:    user.Id,
				ChannelId: ch.Id,
				Quota:     reserved,
				Status:    model.TaskStatusNotStart,
				PrivateData: model.TaskPrivateData{
					BillingSource: service.BillingSourceWallet,
					Submission: &model.TaskSubmissionState{
						Status:    model.TaskSubmissionRecovering,
						UpdatedAt: time.Now().Add(-10 * time.Minute).UnixMilli(),
					},
				},
			}
			require.NoError(t, db.Create(task).Error)
			claimed, ok, err := claimPendingSubmission(task.ID)
			require.NoError(t, err)
			require.True(t, ok)
			if !tc.expiredClaim {
				task = claimed
			}
			status := tc.status
			if status == 0 {
				status = 524
			}
			for range 2 {
				handleRecoveredSubmissionTimeout(t.Context(), task, &http.Response{
					StatusCode: status,
					Body:       io.NopCloser(strings.NewReader(tc.body)),
				})
			}
			var stored model.Task
			require.NoError(t, db.First(&stored, task.ID).Error)
			require.NotNil(t, stored.PrivateData.Submission)
			assert.Equal(t, tc.wantSubmission, stored.PrivateData.Submission.Status)
			assert.Equal(t, tc.wantTaskQuota, stored.Quota)
			if tc.expiredClaim {
				assert.Equal(t, model.TaskStatus(model.TaskStatusNotStart), stored.Status)
				assert.Equal(t, claimed.PrivateData.Submission.UpdatedAt, stored.PrivateData.Submission.UpdatedAt)
			} else {
				assert.Equal(t, model.TaskStatus(model.TaskStatusFailure), stored.Status)
				assert.Equal(t, "100%", stored.Progress)
			}
			var updatedUser model.User
			require.NoError(t, db.First(&updatedUser, user.Id).Error)
			assert.Equal(t, tc.wantBalance, updatedUser.Quota)
			assert.Equal(t, usedQuota, updatedUser.UsedQuota)
			var updatedChannel model.Channel
			require.NoError(t, db.First(&updatedChannel, ch.Id).Error)
			assert.EqualValues(t, usedQuota, updatedChannel.UsedQuota)
		})
	}
}

func TestMarkPendingSubmissionNeedsReviewFailsTaskWithoutRefundingAndRefundEndpointReconciles(t *testing.T) {
	prevRedis := common.RedisEnabled
	common.RedisEnabled = false
	prevLogDB := model.LOG_DB
	t.Cleanup(func() {
		common.RedisEnabled = prevRedis
		model.LOG_DB = prevLogDB
	})
	events := []string{}
	db := setupTaskSubmissionDatabase(t, true, &events)
	model.LOG_DB = db
	require.NoError(t, db.AutoMigrate(&model.User{}, &model.Channel{}, &model.Log{}))
	user := model.User{Username: "needs-review-user", Quota: 500000, UsedQuota: 500000}
	require.NoError(t, db.Create(&user).Error)

	task := &model.Task{
		TaskID:     "task_needs_review_manju",
		Platform:   constant.TaskPlatform("manju"),
		UserId:     user.Id,
		Group:      "default",
		ChannelId:  144,
		Quota:      500000,
		Status:     model.TaskStatusNotStart,
		Progress:   "0%",
		SubmitTime: time.Now().Unix(),
		PrivateData: model.TaskPrivateData{
			Submission: &model.TaskSubmissionState{
				Status:    model.TaskSubmissionPending,
				PluginKey: "manju",
				UpdatedAt: time.Now().UnixMilli(),
			},
		},
	}
	require.NoError(t, db.Create(task).Error)

	markPendingSubmissionNeedsReview(task, &dto.TaskError{
		Code:       "fail_to_fetch_task",
		Message:    `Error 524 from https://manju.my/v1/videos`,
		StatusCode: 524,
	}, "submit")

	var stored model.Task
	require.NoError(t, db.First(&stored, task.ID).Error)
	assert.Equal(t, model.TaskStatus(model.TaskStatusFailure), stored.Status)
	assert.Equal(t, "100%", stored.Progress)
	assert.Positive(t, stored.FinishTime)
	assert.Equal(t, 500000, stored.Quota, "needs_review keeps reserved quota until reconciled")
	assert.Contains(t, stored.FailReason, "Submission outcome unknown (pending review)")
	assert.NotContains(t, stored.FailReason, "https://")
	require.NotNil(t, stored.PrivateData.Submission)
	assert.Equal(t, model.TaskSubmissionNeedsReview, stored.PrivateData.Submission.Status)
	assert.Empty(t, model.GetAllUnFinishSyncTasks(100), "needs_review task must not stay in polling queue")

	// Admin explicitly reconciles and refunds after confirming upstream did not charge.
	refunded, err := service.RefundNeedsReviewTask(t.Context(), task.TaskID, "Verified $0 on manju.my")
	require.NoError(t, err)
	assert.Equal(t, 500000, refunded)

	require.NoError(t, db.First(&stored, task.ID).Error)
	assert.Equal(t, model.TaskStatus(model.TaskStatusFailure), stored.Status)
	assert.Equal(t, 0, stored.Quota)
	require.NotNil(t, stored.PrivateData.Submission)
	assert.Equal(t, model.TaskSubmissionFailed, stored.PrivateData.Submission.Status)

	var updatedUser model.User
	require.NoError(t, db.First(&updatedUser, user.Id).Error)
	assert.Equal(t, 1000000, updatedUser.Quota)
	assert.Equal(t, 500000, updatedUser.UsedQuota, "needs_review never logged consumption, so used_quota must remain unchanged")

	// Second attempt must be rejected idempotently with zero double refund.
	_, err = service.RefundNeedsReviewTask(t.Context(), task.TaskID, "duplicate click")
	assert.ErrorIs(t, err, service.ErrNeedsReviewTaskInvalid)
}
