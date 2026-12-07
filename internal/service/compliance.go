package service

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"mqpay/api/ent"
	"mqpay/api/ent/platformsetting"
	"mqpay/api/internal/db"
	"mqpay/api/internal/snowflake"
)

const (
	ComplianceSettingKey = "compliance_acknowledgement_v1"
	ComplianceVersion    = "v1"

	complianceSeg1 = "我已阅读并理解上述合规声明提醒"
	complianceSeg2 = "知悉相关法律风险"
	complianceSeg3 = "并确认自行承担部署运营和收费行为产生的法律责任"
	complianceFull = "我已阅读并理解上述合规声明提醒，知悉相关法律风险，并确认自行承担部署、运营和收费行为产生的法律责任"
)

var (
	ErrComplianceTextMismatch       = errors.New("compliance_text_mismatch")
	ErrComplianceAlreadyAcknowledged = errors.New("compliance_already_acknowledged")
)

// ComplianceStatus 合规声明确认状态。
type ComplianceStatus struct {
	Acknowledged           bool   `json:"acknowledged"`
	AcknowledgedAt         string `json:"acknowledged_at,omitempty"`
	AcknowledgedByAdminID  string `json:"acknowledged_by_admin_id,omitempty"`
	AcknowledgedByUsername string `json:"acknowledged_by_username,omitempty"`
	Version                string `json:"version,omitempty"`
}

type complianceRecord struct {
	Acknowledged           bool   `json:"acknowledged"`
	AcknowledgedAt         string `json:"acknowledged_at"`
	AcknowledgedByAdminID  int64  `json:"acknowledged_by_admin_id"`
	AcknowledgedByUsername string `json:"acknowledged_by_username"`
	AcknowledgedText       string `json:"acknowledged_text"`
	Version                string `json:"version"`
	ClientIP               string `json:"client_ip,omitempty"`
	UserAgent              string `json:"user_agent,omitempty"`
}

// ComplianceService 支付/交易相关合规声明一次性确认。
type ComplianceService struct {
	db      *db.Client
	acked   atomic.Bool
	writeMu sync.Mutex
}

func NewComplianceService(db *db.Client) *ComplianceService {
	s := &ComplianceService{db: db}
	if st, err := s.Status(context.Background()); err == nil && st.Acknowledged {
		s.acked.Store(true)
	}
	return s
}

func (s *ComplianceService) IsAcknowledged() bool {
	return s != nil && s.acked.Load()
}

func (s *ComplianceService) Status(ctx context.Context) (*ComplianceStatus, error) {
	rec, err := s.load(ctx)
	if err != nil {
		return nil, err
	}
	if rec == nil || !rec.Acknowledged || rec.Version != ComplianceVersion {
		return &ComplianceStatus{Acknowledged: false, Version: ComplianceVersion}, nil
	}
	out := &ComplianceStatus{
		Acknowledged:           true,
		AcknowledgedAt:         rec.AcknowledgedAt,
		AcknowledgedByUsername: rec.AcknowledgedByUsername,
		Version:                rec.Version,
	}
	if rec.AcknowledgedByAdminID > 0 {
		out.AcknowledgedByAdminID = fmt.Sprintf("%d", rec.AcknowledgedByAdminID)
	}
	return out, nil
}

type ComplianceAcknowledgeInput struct {
	Segment1  string
	Segment2  string
	Segment3  string
	AdminID   int64
	Username  string
	ClientIP  string
	UserAgent string
}

func (s *ComplianceService) Acknowledge(ctx context.Context, in ComplianceAcknowledgeInput) error {
	seg1 := strings.TrimSpace(in.Segment1)
	seg2 := strings.TrimSpace(in.Segment2)
	seg3 := strings.TrimSpace(in.Segment3)
	if seg1 != complianceSeg1 || seg2 != complianceSeg2 || seg3 != complianceSeg3 {
		return ErrComplianceTextMismatch
	}
	const prefix = "并确认自行承担部署"
	if !strings.HasPrefix(seg3, prefix) {
		return ErrComplianceTextMismatch
	}
	full := seg1 + "，" + seg2 + "，" + prefix + "、" + seg3[len(prefix):]
	if full != complianceFull {
		return ErrComplianceTextMismatch
	}

	s.writeMu.Lock()
	defer s.writeMu.Unlock()
	if s.acked.Load() {
		return ErrComplianceAlreadyAcknowledged
	}
	cur, err := s.load(ctx)
	if err != nil {
		return err
	}
	if cur != nil && cur.Acknowledged && cur.Version == ComplianceVersion {
		s.acked.Store(true)
		return ErrComplianceAlreadyAcknowledged
	}

	rec := complianceRecord{
		Acknowledged:           true,
		AcknowledgedAt:         time.Now().UTC().Format(time.RFC3339),
		AcknowledgedByAdminID:  in.AdminID,
		AcknowledgedByUsername: in.Username,
		AcknowledgedText:       complianceFull,
		Version:                ComplianceVersion,
		ClientIP:               in.ClientIP,
		UserAgent:              in.UserAgent,
	}
	raw, err := json.Marshal(rec)
	if err != nil {
		return err
	}
	if err := s.upsert(ctx, string(raw)); err != nil {
		return err
	}
	s.acked.Store(true)
	return nil
}

func (s *ComplianceService) load(ctx context.Context) (*complianceRecord, error) {
	row, err := s.db.Ent().PlatformSetting.Query().
		Where(platformsetting.KeyEQ(ComplianceSettingKey)).
		Only(ctx)
	if err != nil {
		if ent.IsNotFound(err) {
			return nil, nil
		}
		return nil, err
	}
	var rec complianceRecord
	if err := json.Unmarshal([]byte(row.Value), &rec); err != nil {
		return nil, fmt.Errorf("compliance decode: %w", err)
	}
	return &rec, nil
}

func (s *ComplianceService) upsert(ctx context.Context, value string) error {
	row, err := s.db.Ent().PlatformSetting.Query().
		Where(platformsetting.KeyEQ(ComplianceSettingKey)).
		Only(ctx)
	if err != nil {
		if ent.IsNotFound(err) {
			id, err := snowflake.NextID()
			if err != nil {
				return err
			}
			_, err = s.db.Ent().PlatformSetting.Create().
				SetID(id).
				SetKey(ComplianceSettingKey).
				SetValue(value).
				Save(ctx)
			return err
		}
		return err
	}
	_, err = s.db.Ent().PlatformSetting.UpdateOneID(row.ID).SetValue(value).Save(ctx)
	return err
}
