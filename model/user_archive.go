package model

import (
	"context"
	"errors"
	"fmt"
	"strings"

	"github.com/QuantumNous/new-api/common"
	"gorm.io/gorm"
	"gorm.io/gorm/clause"
)

type userArchiveSource struct {
	name, owner, fields string
	entity              any
}

// Explicit projections deliberately do not grow when a model acquires a new
// credential/private field. Names below are Go fields, resolved by GORM so
// reserved words and custom column names work on all supported databases.
var userArchiveSources = []userArchiveSource{
	{"account", "Id", "Id Username DisplayName AvatarUrl Role Status BanReason BanUntil BannedAt SuspendReason SuspendedUntil SuspendedAt WarningCount Email GitHubId DiscordId DiscordUsername OidcId WeChatId TelegramId Quota UsedQuota RequestsBalance TokensBalance RequestCount Group AffCode AffCount AffQuota AffHistoryQuota InviterId ReferralQuota ReferralDisplay ReferralUsedDisplay DeletedAt LinuxDOId Setting Remark StripeCustomer ShiftEndsAt CreatedAt LastLoginAt", &User{}},
	{"api_keys", "UserId", "Id UserId Status Name CreatedTime AccessedTime ExpiredTime RemainQuota UnlimitedQuota ModelLimitsEnabled ModelLimits AllowIps UsedQuota Group CrossGroupRetry AutoGroups DeletedAt", &Token{}},
	{"scoped_api_keys", "CreatedBy", "Id Scope Name KeyPrefix Enabled CreatedBy LastUsedAt CreatedAt", &ScopedAPIKey{}},
	{"sessions", "UserID", "UserID Status LoginMethod IP UserAgent CreatedAt LastActiveAt ExpiresAt RevokedAt RevokedReason", &UserSession{}},
	{"auth_flows", "UserId", "Id Purpose Provider Intent UserId CreatedAt ExpiresAt ConsumedAt", &AuthFlow{}},
	{"external_identities", "UserId", "Id Provider Subject UserId CreatedAt", &ExternalIdentityClaim{}},
	{"oauth_bindings", "UserId", "Id UserId ProviderId ProviderUserId CreatedAt", &UserOAuthBinding{}},
	{"passkeys", "UserID", "ID UserID AttestationType AAGUID SignCount CloneWarning UserPresent UserVerified BackupEligible BackupState Transports Attachment LastUsedAt CreatedAt UpdatedAt DeletedAt", &PasskeyCredential{}},
	{"two_factor", "UserId", "Id UserId IsEnabled FailedAttempts LockedUntil LastUsedAt CreatedAt UpdatedAt DeletedAt", &TwoFA{}},
	{"two_factor_backup_codes", "UserId", "Id UserId IsUsed UsedAt CreatedAt DeletedAt", &TwoFABackupCode{}},
	{"topups", "UserId", "Id UserId Amount Money TradeNo PaymentMethod PaymentProvider CreateTime CompleteTime Status", &TopUp{}},
	{"crypto_deposits", "UserId", "Id UserId Username Network Address Amount Quota ReferenceCode TradeNo TxHash SenderAddress Status RejectReason CreateTime CompleteTime", &CryptoDeposit{}},
	{"subscription_orders", "UserId", "Id UserId PlanId Money TradeNo PaymentMethod PaymentProvider Status CreateTime CompleteTime", &SubscriptionOrder{}},
	{"subscriptions", "UserId", "Id UserId PlanId AmountTotal AmountUsed StartTime EndTime Status Source LastResetTime NextResetTime UpgradeGroup PrevUserGroup DowngradeGroup AllowWalletOverflow CreatedAt UpdatedAt", &UserSubscription{}},
	{"subscription_reservations", "UserId", "Id RequestId UserId UserSubscriptionId PreConsumed Status CreatedAt UpdatedAt", &SubscriptionPreConsumeRecord{}},
	{"balance_packages", "UserId", "Id UserId RedemptionId Name Type InitialAmount RemainingAmount ModelFilterMode Models ExpiredAt CreatedAt UpdatedAt", &UserBalancePackage{}},
	{"redeemed_codes", "UsedUserId", "Id Status Name Quota Type ModelFilterMode Models CreatedTime RedeemedTime UsedUserId DeletedAt ExpiredTime", &Redemption{}},
	{"wallet_holds", "UserID", "ID UserID State Source Reference CreatedAt ResolvedAt SettlementDelta ResolvedBy ResolutionNote", &WalletTransferHold{}},
	{"wallet_events", "UserID", "HoldID EventKey UserID Delta TokenID TokenDelta CreatedAt", &WalletHoldEvent{}},
	{"checkins", "UserId", "Id UserId CheckinDate QuotaAwarded CreatedAt", &Checkin{}},
	{"model_windows", "UserID", "UserID RuleID ResetAt Requests Input Output Total", &ModelWindow{}},
	{"model_aliases", "UserId", "Id UserId Alias TargetModel Description SystemPrompt CreatedAt UpdatedAt", &UserModelAlias{}},
	{"warnings", "UserId", "Id UserId AdminId AdminName Reason AcknowledgedAt CreatedAt", &UserWarning{}},
	{"ip_activity", "UserId", "Id UserId Username IP UserAgent Action SeenCount FirstSeenAt LastSeenAt", &UserIPActivity{}},
	{"suspicious_events", "UserId", "Id UserId Username EventType Severity RiskScore IP Status ReviewedBy ReviewedAt CreatedAt", &SuspiciousEvent{}},
	{"tickets", "UserId", "Id UserId IsGuest IsLiveSupport ClientIP Title Category Priority Status LastReplyAt IsClaimed AssignedAdminId HumanConnected Rating CreatedAt UpdatedAt", &Ticket{}},
	{"ticket_messages", "", "Id TicketId UserId IsAdmin IsSystem Content Attachments CreatedAt", &TicketMessage{}},
	{"playground_chats", "UserId", "Id UserId ChatUUID Title Model MessagesJSON ArtifactFilesJSON LastAccessedAt CreatedAt UpdatedAt", &PlaygroundChat{}},
	{"playground_files", "UserId", "Id UserId ChatUUID FileUUID Filename SizeBytes MimeType ExpiresAt CreatedAt", &PlaygroundDownloadFile{}},
	{"studio_items", "UserId", "ID UserId ItemId Payload CreatedAt UpdatedAt GenerationState GenerationExpiresAt GenerationReplacesItemID", &StudioItem{}},
	{"video_assets", "UserId", "ID UserId TaskId Size Kind CreatedAt ExpiresAt WarnSent Deleted DeletedReason", &VideoAsset{}},
	{"tasks", "UserId", "ID CreatedAt UpdatedAt TaskID Platform UserId Group ChannelId Quota RefundPending VideoStorageDue Action Status FailReason SubmitTime StartTime FinishTime Progress Properties Data", &Task{}},
	{"midjourney", "UserId", "Id Code UserId Action MjId Prompt PromptEn Description State SubmitTime StartTime FinishTime ImageUrl VideoUrl VideoUrls Status Progress FailReason ChannelId Quota Buttons Properties TokenId BillingChannelId BillingPending RefundPending WalletHoldID", &Midjourney{}},
	{"batch_files", "UserId", "Id UserId TokenId Filename Purpose Bytes Status CreatedAt", &BatchFile{}},
	{"batch_jobs", "UserId", "Id UserId TokenId TokenName ChannelId GroupName ModelName Endpoint InputFileId OutputFileId ErrorFileId UpstreamBatchId ExecutionMode Status CompletionWindow RequestCountsTotal RequestCountsCompleted RequestCountsFailed Metadata Errors QuotaCharged PromptTokens CompletionTokens CreatedAt InProgressAt ExpiresAt FinalizingAt CompletedAt FailedAt CancellingAt CancelledAt UpdatedAt", &BatchJob{}},
	{"fine_tuning_jobs", "UserId", "Id JobID UserId TokenId Model FineTunedModel TrainingFile ValidationFile Hyperparameters Status TrainedTokens Error Provider GPU Method Quantization TaskType RamTier Progress ModelSource ModelSourceURL DeploymentID DurationSeconds DatasetBytes EstimatedCostUSD BilledQuota BilledSeconds CompatWarningAcknowledged CompatWarningReason CheckpointEpoch CheckpointStep AttemptCount EvalReportJSON ServingStatus ServingDeploymentID ServingProvider ServingGPU ServingRamTier ServingStartedAt ServingLastBilledAt ServingLastRequestAt ServingIdleTimeoutSeconds ServingAutoWake ServingBilledSeconds ServingBilledQuota ServingError ServingStopReason CreatedAt FinishedAt ExpiresAt ExpiryWarningSentAt FilesPurgedAt UpdatedAt", &FineTuningJob{}},
	{"deployments", "OwnerUserID", "Id OwnerUserID FineTuningJobID Provider AccountID AccountLabel Name ModelID ModelRepo ModelFile ModelFiles TaskType Accelerator FallbackAccelerators HighRAM CPUCores MemoryGB Group Priority Weight Enabled IdleTimeoutSeconds Status CreatedTime UpdatedTime", &NotebookDeployment{}},
	{"blog_comments", "UserId", "Id BlogId PostId UserId Username Avatar ParentId Content LikeCount DislikeCount CreatedAt", &BlogComment{}},
	{"blog_reactions", "UserId", "Id BlogId TargetType TargetId UserId Value CreatedAt", &BlogReaction{}},
	{"ad_impressions", "UserId", "Id AdId IsAdsense Ip Referrer UserAgent IsMember UserId Username CreatedAt", &AdImpression{}},
	{"byog_nodes", "UserId", "Id NodeId UserId DeviceName DeviceType OS Arch HWID CpuModel CpuCores GpuModel NpuModel PhysicalRamMB SwapRamMB VramMB SharedVramMB TeeSupported TeeType BandwidthDownMbps BandwidthUpMbps PingMs NetworkType IpAddress IpType Country City Latitude Longitude Status OperatingMode PowerProfile ScheduleConfig AllocatedDiskGB TotalDiskGB FreeDiskGB Disks AllocatedVramGB AllocatedRamGB AllocatedCores HotStartEnabled KvCacheType WifiOnlyDownload MonthlyDataLimitMB MonthlyDataUsedMB RunOnlyWhileCharging BatteryCutoffEnabled BatteryCutoffPercent MaxBatteryTemp BatteryTempSupported CpuTemp GpuTemp BatteryTemp FanSpeed BatteryPercent IsCharging CurrentTps CurrentTtftMs TotalTokensProcessed TotalEarnedCredits UptimeSeconds ReputationScore ActiveMultipliers InstalledModels DownloadQueue ModelStatus DownloadStatus DownloadedMB TotalMB DownloadProgress DownloadModelId DownloadSpeedBps EtaSeconds DownloadStartedAt ActiveVramModel LastHeartbeatAt CreatedAt UpdatedAt", &ByogNode{}},
	{"byog_bans", "UserId", "Id NodeId UserId HWID BanReason ViolationCode TestId TestPrompt ExpectedLogprob ActualLogprob Tolerance DetailedLogs IsActive BannedAt AppealedAt AppealTicketId", &ByogNodeBan{}},
	{"byog_crash_reports", "UserId", "Id NodeId UserId ErrorCode ErrorMessage StackTrace MemoryUsageMB ModelId Recommendation CreatedAt", &ByogCrashReport{}},
	{"byog_pairing_sessions", "UserId", "UserId ExpiresAt", &ByogPairingSession{}},
	{"byog_reward_claims", "UserId", "Id UserId RewardItemId RewardTitle TokensBurned Status AdminNotes TicketId VerificationLog CreatedAt UpdatedAt", &ByogRewardClaim{}},
	{"byog_p2p_tracker", "", "Id ModelId ChunkIndex NodeId LastAnnounceAt", &ByogP2PTracker{}},
}

// WalkUserArchiveRecords emits a nil record before each dataset (including
// empty datasets), then one explicit, credential-free projection per retained
// row. Callbacks must not query DB while its streaming cursor is open.
func WalkUserArchiveRecords(ctx context.Context, userID int, visit func(string, map[string]any) error) error {
	if userID <= 0 || DB == nil {
		return errors.New("invalid archive owner or database")
	}
	for _, source := range userArchiveSources {
		if err := ctx.Err(); err != nil {
			return err
		}
		if err := visit(source.name, nil); err != nil {
			return err
		}
		q := DB.WithContext(ctx).Unscoped().Model(source.entity)
		stmt := &gorm.Statement{DB: DB}
		if err := stmt.Parse(source.entity); err != nil {
			return err
		}
		columns := make([]clause.Column, 0)
		for _, name := range strings.Fields(source.fields) {
			field := stmt.Schema.FieldsByName[name]
			if field == nil || field.DBName == "" {
				return fmt.Errorf("invalid archive projection %s.%s", source.name, name)
			}
			columns = append(columns, clause.Column{Name: field.DBName})
		}
		switch source.name {
		case "ticket_messages":
			q = q.Where("ticket_id IN (?)", DB.Model(&Ticket{}).Select("id").Where("user_id = ?", userID))
		case "byog_p2p_tracker":
			q = q.Where("node_id IN (?)", DB.Model(&ByogNode{}).Select("node_id").Where("user_id = ?", userID))
		default:
			q = q.Where(clause.Eq{Column: clause.Column{Name: stmt.Schema.FieldsByName[source.owner].DBName}, Value: userID})
		}
		rows, err := q.Clauses(clause.Select{Columns: columns}).Rows()
		if err != nil {
			return fmt.Errorf("archive dataset %s: %w", source.name, err)
		}
		for rows.Next() {
			record := make(map[string]any, len(columns))
			values := make([]any, len(columns))
			pointers := make([]any, len(columns))
			for i := range values {
				pointers[i] = &values[i]
			}
			if err = rows.Scan(pointers...); err != nil {
				break
			}
			for i, col := range columns {
				if b, ok := values[i].([]byte); ok {
					values[i] = string(b)
				}
				record[col.Name] = values[i]
			}
			if source.name == "account" {
				// URLs can themselves contain webhook/Bark credentials. Export
				// only the independently safe settings, not a denylist of keys.
				var settings map[string]any
				if raw, ok := record["setting"].(string); ok && raw != "" {
					if err = common.UnmarshalJsonStr(raw, &settings); err != nil {
						break
					}
				}
				safe := make(map[string]any)
				for _, key := range strings.Fields("notify_type quota_warning_threshold notification_email gotify_priority upstream_model_update_notify_enabled accept_unset_model_ratio_model record_ip_log sidebar_modules billing_preference billing_priority language preferred_currency marketing_email_opt_out blocked_channels blocked_models disable_request_logging") {
					if v, ok := settings[key]; ok {
						safe[key] = v
					}
				}
				record["setting"] = safe
			}
			if err = visit(source.name, record); err != nil {
				break
			}
		}
		rowErr := rows.Err()
		closeErr := rows.Close()
		if err != nil {
			return err
		}
		if rowErr != nil {
			return rowErr
		}
		if closeErr != nil {
			return closeErr
		}
	}
	return ctx.Err()
}

// WalkUserArchiveLogs uses bounded batches on LOG_DB, which can be a separate
// database. It never holds a cursor while invoking the payload loader.
func WalkUserArchiveLogs(ctx context.Context, userID, maxID int, requestID *string, visit func(*Log) error) error {
	if LOG_DB == nil || userID <= 0 {
		return errors.New("invalid archive log database or owner")
	}
	lastID := 0
	for {
		q := LOG_DB.WithContext(ctx).Where("user_id = ? AND id > ? AND id <= ?", userID, lastID, maxID)
		if requestID != nil {
			q = q.Where("request_id = ?", *requestID)
		}
		var batch []Log
		if err := q.Order("id ASC").Limit(128).Find(&batch).Error; err != nil {
			return err
		}
		if len(batch) == 0 {
			return ctx.Err()
		}
		for i := range batch {
			if err := ctx.Err(); err != nil {
				return err
			}
			if err := visit(&batch[i]); err != nil {
				return err
			}
			lastID = batch[i].Id
		}
	}
}

func UserArchiveLogBoundary(ctx context.Context, userID int) (int, error) {
	if LOG_DB == nil || userID <= 0 {
		return 0, errors.New("invalid archive log database or owner")
	}
	var last Log
	err := LOG_DB.WithContext(ctx).Select("id").Where("user_id = ?", userID).Order("id DESC").Limit(1).Find(&last).Error
	return last.Id, err
}

func UserArchiveFirstRequestLog(ctx context.Context, userID int, requestID string) (int, error) {
	var first Log
	err := LOG_DB.WithContext(ctx).Select("id").Where("user_id = ? AND request_id = ?", userID, requestID).Order("id ASC").Take(&first).Error
	return first.Id, err
}

// Payload storage predates owner columns. A request ID alone is never authority:
// require a retained owned log and reject IDs associated with any other owner.
func UserArchivePayloadOwner(ctx context.Context, userID int, requestID string) (bool, error) {
	if LOG_DB == nil || userID <= 0 || requestID == "" {
		return false, errors.New("invalid archive payload owner")
	}
	var owned, foreign Log
	err := LOG_DB.WithContext(ctx).Select("id").Where("request_id = ? AND user_id = ?", requestID, userID).Limit(1).Find(&owned).Error
	if err != nil || owned.Id == 0 {
		return false, err
	}
	err = LOG_DB.WithContext(ctx).Select("id").Where("request_id = ? AND user_id <> ?", requestID, userID).Limit(1).Find(&foreign).Error
	return foreign.Id == 0, err
}

func GetArchiveLogPayloadRecord(ctx context.Context, requestID string, maxBytes int64) (string, error) {
	if DB == nil || maxBytes <= 0 {
		return "", errors.New("invalid archive database or payload limit")
	}
	var row LogPayloadRecord
	// SUBSTR is supported by all three SQL dialects. Bound the returned value
	// even if a concurrent writer replaces a previously small payload. SQL text
	// lengths may count characters, so the caller also checks actual UTF-8 bytes.
	err := DB.WithContext(ctx).Model(&LogPayloadRecord{}).Select("SUBSTR(payload, 1, ?) AS payload", maxBytes+1).Where("request_id = ?", requestID).Take(&row).Error
	return row.Payload, err
}
