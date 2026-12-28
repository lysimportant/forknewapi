package controller

import (
	"errors"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/QuantumNous/new-api/common"
	"github.com/QuantumNous/new-api/model"
	"github.com/gin-gonic/gin"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"gorm.io/gorm"
)

// TestAdminUserListFrozenQuota exercises the existing pagination and search endpoints
// with the same ledger projection and the existing three-database controller fixture.
func TestAdminUserListFrozenQuota(t *testing.T) {
	db := setupManageUserTestDB(t)
	require.NoError(t, db.AutoMigrate(&model.InviteReward{}))
	users := []model.User{
		{Username: "invite-list-first", AffCode: "invite-list-1", Group: "test", Quota: 10, AffQuota: 500},
		{Username: "invite-list-second", AffCode: "invite-list-2", Group: "test", Quota: 20, AffQuota: 0},
		{Username: "unrelated", AffCode: "invite-list-3", Group: "other", Quota: 30, AffQuota: 900},
	}
	require.NoError(t, db.Create(&users).Error)
	now := common.GetTimestamp()
	rewards := []model.InviteReward{
		{UserId: users[0].Id, Kind: model.InviteRewardKindTopUp, SourceKey: "deposit-1", CreatedAt: now, AvailableAt: now + 3600, Quota: 400, RemainingQuota: 300},
		{UserId: users[0].Id, Kind: model.InviteRewardKindHistory, SourceKey: "history", CreatedAt: now, Quota: 200, RemainingQuota: 200},
		{UserId: users[2].Id, Kind: model.InviteRewardKindTopUp, SourceKey: "deposit-2", CreatedAt: now, AvailableAt: now + 3600, Quota: 900, RemainingQuota: 900},
	}
	require.NoError(t, db.Create(&rewards).Error)

	gin.SetMode(gin.TestMode)
	router := gin.New()
	router.GET("/api/user/", GetAllUsers)
	router.GET("/api/user/search", SearchUsers)
	ledgerQueries := 0
	failLedgerQuery := false
	require.NoError(t, db.Callback().Row().Before("gorm:row").Register("test:user_list_frozen_query", func(tx *gorm.DB) {
		if tx.Statement.Table != "invite_rewards" {
			return
		}
		ledgerQueries++
		if failLedgerQuery {
			tx.AddError(errors.New("synthetic ledger query failure"))
		}
	}))

	for _, tc := range []struct {
		name, path string
		page, size int
		total      int
		want       []model.User
	}{
		{"list", "/api/user/?sort_by=id&sort_order=asc&p=1&page_size=2", 1, 2, 3, users[:2]},
		{"list second page", "/api/user/?sort_by=id&sort_order=asc&p=2&page_size=2", 2, 2, 3, users[2:]},
		{"search", "/api/user/search?keyword=invite-list&sort_by=id&sort_order=asc&p=1&page_size=10", 1, 10, 2, users[:2]},
		{"empty page", "/api/user/?sort_by=id&sort_order=asc&p=3&page_size=2", 3, 2, 3, nil},
		{"empty search", "/api/user/search?keyword=missing&sort_by=id&sort_order=asc&p=1&page_size=10", 1, 10, 0, nil},
	} {
		t.Run(tc.name, func(t *testing.T) {
			ledgerQueries = 0
			recorder := httptest.NewRecorder()
			router.ServeHTTP(recorder, httptest.NewRequest(http.MethodGet, tc.path, nil))
			assert.Equal(t, http.StatusOK, recorder.Code)
			var response struct {
				Success bool `json:"success"`
				Data    struct {
					Page     int `json:"page"`
					PageSize int `json:"page_size"`
					Total    int `json:"total"`
					Items    []struct {
						model.User
						AffFrozenQuota *int `json:"aff_frozen_quota"`
					} `json:"items"`
				} `json:"data"`
			}
			require.NoError(t, common.Unmarshal(recorder.Body.Bytes(), &response))
			require.True(t, response.Success)
			assert.Equal(t, tc.page, response.Data.Page)
			assert.Equal(t, tc.size, response.Data.PageSize)
			assert.Equal(t, tc.total, response.Data.Total)
			require.NotNil(t, response.Data.Items)
			require.Len(t, response.Data.Items, len(tc.want))
			for i, item := range response.Data.Items {
				assert.Equal(t, tc.want[i].Id, item.Id)
				assert.Equal(t, tc.want[i].Username, item.Username)
				assert.Equal(t, tc.want[i].Quota, item.Quota)
				assert.Equal(t, tc.want[i].AffQuota, item.AffQuota)
				require.NotNil(t, item.AffFrozenQuota)
				assert.Equal(t, map[int]int{users[0].Id: 300, users[2].Id: 900}[item.Id], *item.AffFrozenQuota)
			}
			if len(tc.want) == 0 {
				assert.Zero(t, ledgerQueries)
			} else {
				assert.Equal(t, 1, ledgerQueries)
			}
		})
	}

	failLedgerQuery = true
	for _, path := range []string{"/api/user/", "/api/user/search?keyword=invite-list"} {
		recorder := httptest.NewRecorder()
		router.ServeHTTP(recorder, httptest.NewRequest(http.MethodGet, path, nil))
		var response struct {
			Success bool   `json:"success"`
			Message string `json:"message"`
		}
		require.NoError(t, common.Unmarshal(recorder.Body.Bytes(), &response))
		assert.False(t, response.Success)
		assert.NotEmpty(t, response.Message)
		assert.NotContains(t, recorder.Body.String(), "aff_frozen_quota")
		assert.NotContains(t, recorder.Body.String(), "synthetic ledger query failure")
	}

	// The ordinary user representation stays unchanged; only admin list responses add the field.
	encoded, err := common.Marshal(&users[0])
	require.NoError(t, err)
	assert.NotContains(t, string(encoded), `"aff_frozen_quota"`)
}
