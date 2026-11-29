package accounts

import (
	"context"
	"fmt"
	"log"
	"strings"
	"time"

	"github.com/google/uuid"
)

// mergeAndSaveAccount 在锁内将凭证落盘并更新索引，仅作测试夹具使用。
func (m *Manager) mergeAndSaveAccount(tokenFile OAuthTokenFile, email, name string) (Account, error) {
	acc, err := m.mergeAndSaveAccountLocked(tokenFile, email, name)
	if err != nil {
		return Account{}, err
	}
	m.refreshQuotaAfterLogin(acc.ID)
	return acc, nil
}

func (m *Manager) mergeAndSaveAccountLocked(tokenFile OAuthTokenFile, email, name string) (Account, error) {
	m.mu.Lock()
	defer m.mu.Unlock()

	for i, acc := range m.index.Accounts {
		if acc.ID != SystemAccountID && acc.Email != "" && strings.EqualFold(acc.Email, email) {
			return m.updateAccountTokenLocked(i, tokenFile, "", name)
		}
	}

	accountID := uuid.NewString()
	if err := m.setupAccountLayout(accountID); err != nil {
		return Account{}, fmt.Errorf("setup layout for %s: %w", accountID, err)
	}

	writeErr := m.withTokenLock(accountID, func(tokenPath string) error {
		return atomicWriteJSON(tokenPath, tokenFile)
	})
	if writeErr != nil {
		return Account{}, fmt.Errorf("write initial token for %s: %w", accountID, writeErr)
	}

	devProfile := generateDeviceProfile()
	newAcc := Account{
		ID:            accountID,
		Email:         email,
		Name:          name,
		Label:         "",
		Status:        StatusActive,
		StatusReason:  "",
		On:            true,
		Order:         len(m.index.Accounts),
		Weight:        100,
		ProjectID:     "",
		Tier:          "",
		DeviceProfile: devProfile,
		Quota:         make(map[string]QuotaGroup),
		QuotaReadAt:   "",
		QuotaStale:    false,
		AddedAt:       m.opts.Now().UTC().Format(time.RFC3339),
	}

	m.index.Accounts = append(m.index.Accounts, newAcc)
	if err := m.saveIndexLocked(); err != nil {
		return Account{}, err
	}

	return newAcc, nil
}

func (m *Manager) updateAccountTokenLocked(idx int, tokenFile OAuthTokenFile, email, name string) (Account, error) {
	accID := m.index.Accounts[idx].ID
	writeErr := m.withTokenLock(accID, func(tokenPath string) error {
		return atomicWriteJSON(tokenPath, tokenFile)
	})
	if writeErr != nil {
		return Account{}, fmt.Errorf("write updated token: %w", writeErr)
	}

	m.index.Accounts[idx].Status = StatusActive
	m.index.Accounts[idx].StatusReason = ""
	if email != "" && m.index.Accounts[idx].Email == "" {
		m.index.Accounts[idx].Email = email
	}
	if name != "" && m.index.Accounts[idx].Name == "" {
		m.index.Accounts[idx].Name = name
	}
	if err := m.saveIndexLocked(); err != nil {
		return Account{}, err
	}
	return cloneAccount(m.index.Accounts[idx]), nil
}

func (m *Manager) refreshQuotaAfterLogin(id string) {
	m.lastRefreshMu.Lock()
	delete(m.lastRefresh, id)
	m.lastRefreshMu.Unlock()
	if m.autoQuota.Load() {
		go func() {
			if err := m.RefreshQuota(context.Background(), id); err != nil {
				log.Printf("agy: async quota refresh for %s: %v", id, err)
			}
		}()
	}
}
