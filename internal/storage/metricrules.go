package storage

import (
	"errors"
	"time"

	"gorm.io/gorm"
)

// ValidMetricName reports whether the metric can be used in a rule.
func ValidMetricName(m string) bool {
	switch m {
	case "cpu_usage", "mem_usage", "load1", "load5", "load15",
		"net_rx_bps", "net_tx_bps", "disk_used_percent":
		return true
	}
	return false
}

// ValidOperator reports whether the comparison operator is supported.
func ValidOperator(op string) bool {
	switch op {
	case "gt", "ge", "lt", "le":
		return true
	}
	return false
}

type MetricRuleStore struct{ db *gorm.DB }

func NewMetricRuleStore(db *gorm.DB) *MetricRuleStore { return &MetricRuleStore{db: db} }

func (s *MetricRuleStore) Create(r *MetricRule) error {
	return s.db.Create(r).Error
}

func (s *MetricRuleStore) Get(id uint) (*MetricRule, error) {
	var r MetricRule
	if err := s.db.First(&r, id).Error; err != nil {
		if errors.Is(err, gorm.ErrRecordNotFound) {
			return nil, ErrNotFound
		}
		return nil, err
	}
	return &r, nil
}

func (s *MetricRuleStore) List() ([]MetricRule, error) {
	var items []MetricRule
	err := s.db.Order("id ASC").Find(&items).Error
	return items, err
}

// Update applies non-nil fields only.
func (s *MetricRuleStore) Update(id uint, updates map[string]any) error {
	if len(updates) == 0 {
		return nil
	}
	res := s.db.Model(&MetricRule{}).Where("id = ?", id).Updates(updates)
	if res.Error != nil {
		return res.Error
	}
	if res.RowsAffected == 0 {
		return ErrNotFound
	}
	return nil
}

func (s *MetricRuleStore) Delete(id uint) error {
	res := s.db.Delete(&MetricRule{}, id)
	if res.Error != nil {
		return res.Error
	}
	if res.RowsAffected == 0 {
		return ErrNotFound
	}
	return nil
}

// ListEnabled returns enabled rules; used by the alert engine's cache.
func (s *MetricRuleStore) ListEnabled() ([]MetricRule, error) {
	var items []MetricRule
	err := s.db.Where("enabled = ?", true).Find(&items).Error
	return items, err
}

// Touch updates UpdatedAt; the engine cache keys off the max value.
func (s *MetricRuleStore) Touch() {
	s.db.Model(&MetricRule{}).Where("1 = 1").Update("updated_at", time.Now().UTC())
}

// Sentinel returns a value that changes whenever any rule row changes; the
// alert engine uses it to refresh its cache cheaply.
func (s *MetricRuleStore) Sentinel() string {
	var v *string
	if err := s.db.Raw("SELECT MAX(updated_at) FROM metric_rules").Scan(&v).Error; err != nil {
		return ""
	}
	if v == nil {
		return ""
	}
	return *v
}
