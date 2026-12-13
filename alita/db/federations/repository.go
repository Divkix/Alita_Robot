package federations

import (
	"context"
	"errors"
	"fmt"
	"slices"
	"strings"
	"time"

	"github.com/google/uuid"
	log "github.com/sirupsen/logrus"
	"gorm.io/gorm"
	"gorm.io/gorm/clause"

	"github.com/divkix/Alita_Robot/alita/db"
	"github.com/divkix/Alita_Robot/alita/db/cache"
	"github.com/divkix/Alita_Robot/alita/db/chats"
	"github.com/divkix/Alita_Robot/alita/db/models"
	"github.com/divkix/Alita_Robot/alita/db/user"
)

const (
	maxFedNameLen    = 64
	maxFedSubs       = 5
	missingBanUserID = -9999
)

var (
	ErrAlreadyOwnsFed = errors.New("user already owns a federation")
	ErrAlreadyJoined  = errors.New("chat already joined to a federation")
	ErrAlreadyAdmin   = errors.New("user is already a federation admin")
	ErrOwnerIsAdmin   = errors.New("owner is already a federation admin")
	ErrSubSelf        = errors.New("cannot subscribe a federation to itself")
	ErrAlreadySub     = errors.New("already subscribed")
	ErrSubLimit       = errors.New("subscription limit reached")
)

// MaxSubscriptions is the Rose-compatible per-federation subscription cap.
const MaxSubscriptions = maxFedSubs

func invalidateFed(fedID string, extra ...string) {
	keys := []string{
		FedProjection.Key(fedID),
		FedAdminsProjection.Key(fedID),
		FedSubsProjection.Key(fedID),
	}
	keys = append(keys, extra...)
	for _, key := range keys {
		cache.DeleteCache(key)
	}
}

func invalidateChat(chatID int64) {
	cache.DeleteCache(FedChatProjection.Key(chatID))
}

func invalidateBan(fedID string, userID int64) {
	cache.DeleteCache(FedBanProjection.Key(fedID, userID))
}

func trimFedName(name string) string {
	name = strings.TrimSpace(name)
	if len(name) > maxFedNameLen {
		name = name[:maxFedNameLen]
	}
	return name
}

func CreateFederation(ownerID int64, name string) (*models.Federation, error) {
	name = trimFedName(name)
	if name == "" {
		return nil, fmt.Errorf("federation name is required")
	}
	if err := user.EnsureUserInDb(ownerID, "", ""); err != nil {
		return nil, err
	}
	if existing := GetFedByOwner(ownerID); existing != nil {
		return nil, ErrAlreadyOwnsFed
	}

	fed := &models.Federation{
		FedID:       uuid.NewString(),
		OwnerID:     ownerID,
		Name:        name,
		NotifyOwner: true,
	}
	if err := db.CreateRecord(fed); err != nil {
		log.Errorf("[Federations] CreateFederation: %v", err)
		return nil, err
	}
	invalidateFed(fed.FedID)
	return fed, nil
}

func RenameFederation(ownerID int64, name string) (*models.Federation, error) {
	name = trimFedName(name)
	if name == "" {
		return nil, fmt.Errorf("federation name is required")
	}
	fed := GetFedByOwner(ownerID)
	if fed == nil {
		return nil, gorm.ErrRecordNotFound
	}
	err := db.UpdateRecordWithZeroValues(
		&models.Federation{},
		models.Federation{FedID: fed.FedID},
		map[string]any{"name": name},
	)
	if err != nil {
		log.Errorf("[Federations] RenameFederation: %v", err)
		return nil, err
	}
	invalidateFed(fed.FedID)
	fed.Name = name
	return fed, nil
}

func DeleteFederation(fedID string) error {
	fedID = strings.TrimSpace(fedID)
	if fedID == "" {
		return fmt.Errorf("federation id is required")
	}
	var chatIDs []int64
	var bans []models.FederationBan
	var subscribers []models.FederationSub
	err := db.DB.Transaction(func(tx *gorm.DB) error {
		var fed models.Federation
		err := tx.Clauses(clause.Locking{Strength: "UPDATE"}).
			Where("fed_id = ?", fedID).
			Take(&fed).Error
		if err != nil && !errors.Is(err, gorm.ErrRecordNotFound) {
			return err
		}
		if err := tx.Model(&models.FederationChat{}).
			Where("fed_id = ?", fedID).
			Pluck("chat_id", &chatIDs).Error; err != nil {
			return err
		}
		if err := tx.Where("fed_id = ?", fedID).Find(&bans).Error; err != nil {
			return err
		}
		if err := tx.Where("subscribed_fed_id = ?", fedID).Find(&subscribers).Error; err != nil {
			return err
		}
		if err := tx.Where("fed_id = ?", fedID).Delete(&models.FederationBan{}).Error; err != nil {
			return err
		}
		if err := tx.Where("fed_id = ?", fedID).Delete(&models.FederationAdmin{}).Error; err != nil {
			return err
		}
		if err := tx.Where("fed_id = ?", fedID).Delete(&models.FederationChat{}).Error; err != nil {
			return err
		}
		if err := tx.Where("fed_id = ? OR subscribed_fed_id = ?", fedID, fedID).
			Delete(&models.FederationSub{}).Error; err != nil {
			return err
		}
		return tx.Where("fed_id = ?", fedID).Delete(&models.Federation{}).Error
	})
	if err != nil {
		log.Errorf("[Federations] DeleteFederation: %v", err)
		return err
	}
	invalidateFed(fedID)
	for _, chatID := range chatIDs {
		invalidateChat(chatID)
	}
	for _, ban := range bans {
		invalidateBan(fedID, ban.UserID)
	}
	for _, sub := range subscribers {
		cache.DeleteCache(FedSubsProjection.Key(sub.FedID))
	}
	return nil
}

func GetFed(fedID string) *models.Federation {
	return GetFedContext(context.Background(), fedID)
}

func GetFedContext(ctx context.Context, fedID string) *models.Federation {
	fedID = strings.TrimSpace(fedID)
	if fedID == "" {
		return nil
	}
	result, err := cache.GetFromCacheOrLoad(ctx, FedProjection.Key(fedID), cache.CacheTTLFederation, func(ctx context.Context) (models.Federation, error) {
		var fed models.Federation
		err := db.GetRecordContext(ctx, &fed, models.Federation{FedID: fedID})
		if err != nil {
			return models.Federation{}, err
		}
		return fed, nil
	})
	if err != nil {
		if !errors.Is(err, gorm.ErrRecordNotFound) {
			log.Errorf("[Federations] GetFed: %v", err)
		}
		return nil
	}
	return &result
}

func GetFedByOwner(ownerID int64) *models.Federation {
	var fed models.Federation
	err := db.GetRecord(&fed, models.Federation{OwnerID: ownerID})
	if err != nil {
		if !errors.Is(err, gorm.ErrRecordNotFound) {
			log.Errorf("[Federations] GetFedByOwner: %v", err)
		}
		return nil
	}
	return &fed
}

func GetChatFed(chatID int64) *models.FederationChat {
	return GetChatFedContext(context.Background(), chatID)
}

func GetChatFedContext(ctx context.Context, chatID int64) *models.FederationChat {
	result, err := cache.GetFromCacheOrLoad(ctx, FedChatProjection.Key(chatID), cache.CacheTTLFederation, func(ctx context.Context) (models.FederationChat, error) {
		var row models.FederationChat
		err := db.GetRecordContext(ctx, &row, models.FederationChat{ChatID: chatID})
		if errors.Is(err, gorm.ErrRecordNotFound) {
			return models.FederationChat{}, nil
		}
		if err != nil {
			return models.FederationChat{}, err
		}
		return row, nil
	})
	if err != nil {
		log.Errorf("[Federations] GetChatFed: %v", err)
		return nil
	}
	if result.ChatID == 0 {
		return nil
	}
	return &result
}

func JoinFed(chatID int64, chatName, fedID string) error {
	fed := GetFed(fedID)
	if fed == nil {
		return gorm.ErrRecordNotFound
	}
	if err := chats.EnsureChatInDb(chatID, chatName); err != nil {
		return err
	}
	existing := GetChatFed(chatID)
	if existing != nil {
		if existing.FedID == fed.FedID {
			return nil
		}
		return ErrAlreadyJoined
	}
	row := &models.FederationChat{FedID: fed.FedID, ChatID: chatID}
	if err := db.CreateRecord(row); err != nil {
		log.Errorf("[Federations] JoinFed: %v", err)
		return err
	}
	invalidateChat(chatID)
	return nil
}

func LeaveFed(chatID int64) error {
	existing := GetChatFed(chatID)
	if existing == nil {
		return gorm.ErrRecordNotFound
	}
	err := db.DB.Where("chat_id = ?", chatID).Delete(&models.FederationChat{}).Error
	if err != nil {
		log.Errorf("[Federations] LeaveFed: %v", err)
		return err
	}
	invalidateChat(chatID)
	return nil
}

func SetQuietFed(chatID int64, quiet bool) error {
	existing := GetChatFed(chatID)
	if existing == nil {
		return gorm.ErrRecordNotFound
	}
	err := db.UpdateRecordWithZeroValues(
		&models.FederationChat{},
		models.FederationChat{ChatID: chatID},
		map[string]any{"quiet": quiet},
	)
	if err != nil {
		log.Errorf("[Federations] SetQuietFed: %v", err)
		return err
	}
	invalidateChat(chatID)
	return nil
}

func ListFedChatIDs(fedID string) ([]int64, error) {
	var rows []models.FederationChat
	if err := db.GetRecords(&rows, models.FederationChat{FedID: fedID}); err != nil {
		log.Errorf("[Federations] ListFedChatIDs: %v", err)
		return nil, err
	}
	ids := make([]int64, 0, len(rows))
	for _, row := range rows {
		ids = append(ids, row.ChatID)
	}
	return ids, nil
}

func CountFedChats(fedID string) int {
	var count int64
	if err := db.DB.Model(&models.FederationChat{}).Where("fed_id = ?", fedID).Count(&count).Error; err != nil {
		log.Errorf("[Federations] CountFedChats: %v", err)
		return 0
	}
	return int(count)
}

func CountFedBans(fedID string) int {
	var count int64
	if err := db.DB.Model(&models.FederationBan{}).Where("fed_id = ?", fedID).Count(&count).Error; err != nil {
		log.Errorf("[Federations] CountFedBans: %v", err)
		return 0
	}
	return int(count)
}

func countModel(model any, op string) int64 {
	var count int64
	if err := db.DB.Model(model).Count(&count).Error; err != nil {
		log.Errorf("[Federations] %s: %v", op, err)
		return 0
	}
	return count
}

func LoadFederationStats() (feds, chats, admins, bans, subs int64) {
	feds = countModel(&models.Federation{}, "LoadFederationStats (feds)")
	chats = countModel(&models.FederationChat{}, "LoadFederationStats (chats)")
	admins = countModel(&models.FederationAdmin{}, "LoadFederationStats (admins)")
	bans = countModel(&models.FederationBan{}, "LoadFederationStats (bans)")
	subs = countModel(&models.FederationSub{}, "LoadFederationStats (subs)")
	return
}

func IsFedOwner(fedID string, userID int64) bool {
	fed := GetFed(fedID)
	return fed != nil && fed.OwnerID == userID
}

func IsFedAdmin(fedID string, userID int64) bool {
	if IsFedOwner(fedID, userID) {
		return true
	}
	return slices.Contains(ListFedAdmins(fedID), userID)
}

func listCachedColumn[Row any, ID any](cacheKey, op string, filter Row, pick func(Row) ID) []ID {
	result, err := listCachedColumnE(context.Background(), cacheKey, filter, pick)
	if err != nil {
		log.Errorf("[Federations] %s: %v", op, err)
		return nil
	}
	return result
}

func listCachedColumnE[Row any, ID any](ctx context.Context, cacheKey string, filter Row, pick func(Row) ID) ([]ID, error) {
	return cache.GetFromCacheOrLoad(ctx, cacheKey, cache.CacheTTLFederation, func(ctx context.Context) ([]ID, error) {
		var rows []Row
		if err := db.GetRecordsContext(ctx, &rows, filter); err != nil {
			return nil, err
		}
		ids := make([]ID, 0, len(rows))
		for _, row := range rows {
			ids = append(ids, pick(row))
		}
		return ids, nil
	})
}

func ListFedAdmins(fedID string) []int64 {
	return listCachedColumn(
		FedAdminsProjection.Key(fedID),
		"ListFedAdmins",
		models.FederationAdmin{FedID: fedID},
		func(row models.FederationAdmin) int64 { return row.UserID },
	)
}

func PromoteFedAdmin(fedID string, userID int64) error {
	if IsFedOwner(fedID, userID) {
		return ErrOwnerIsAdmin
	}
	if IsFedAdmin(fedID, userID) {
		return ErrAlreadyAdmin
	}
	if err := user.EnsureUserInDb(userID, "", ""); err != nil {
		return err
	}
	err := db.DB.Clauses(clause.OnConflict{
		Columns:   []clause.Column{{Name: "fed_id"}, {Name: "user_id"}},
		DoNothing: true,
	}).Create(&models.FederationAdmin{FedID: fedID, UserID: userID}).Error
	if err != nil {
		log.Errorf("[Federations] PromoteFedAdmin: %v", err)
		return err
	}
	cache.DeleteCache(FedAdminsProjection.Key(fedID))
	return nil
}

func DemoteFedAdmin(fedID string, userID int64) error {
	result := db.DB.Where("fed_id = ? AND user_id = ?", fedID, userID).Delete(&models.FederationAdmin{})
	if result.Error != nil {
		log.Errorf("[Federations] DemoteFedAdmin: %v", result.Error)
		return result.Error
	}
	if result.RowsAffected == 0 {
		return gorm.ErrRecordNotFound
	}
	cache.DeleteCache(FedAdminsProjection.Key(fedID))
	return nil
}

func ListFedsForAdmin(userID int64) []models.Federation {
	var owned []models.Federation
	if err := db.GetRecords(&owned, models.Federation{OwnerID: userID}); err != nil {
		log.Errorf("[Federations] ListFedsForAdmin owned: %v", err)
	}
	var adminRows []models.FederationAdmin
	if err := db.GetRecords(&adminRows, models.FederationAdmin{UserID: userID}); err != nil {
		log.Errorf("[Federations] ListFedsForAdmin admin: %v", err)
	}
	seen := make(map[string]struct{}, len(owned)+len(adminRows))
	out := make([]models.Federation, 0, len(owned)+len(adminRows))
	for _, fed := range owned {
		seen[fed.FedID] = struct{}{}
		out = append(out, fed)
	}
	for _, row := range adminRows {
		if _, ok := seen[row.FedID]; ok {
			continue
		}
		if fed := GetFed(row.FedID); fed != nil {
			out = append(out, *fed)
		}
	}
	return out
}

func updateFedField(fedID string, fields map[string]any) error {
	if GetFed(fedID) == nil {
		return gorm.ErrRecordNotFound
	}
	err := db.UpdateRecordWithZeroValues(
		&models.Federation{},
		models.Federation{FedID: fedID},
		fields,
	)
	if err != nil {
		log.Errorf("[Federations] updateFedField: %v", err)
		return err
	}
	invalidateFed(fedID)
	return nil
}

func SetRequireReason(fedID string, required bool) error {
	return updateFedField(fedID, map[string]any{"require_reason": required})
}

func SetNotifyOwner(fedID string, notify bool) error {
	return updateFedField(fedID, map[string]any{"notify_owner": notify})
}

func SetFedLogChat(fedID string, logChatID int64) error {
	return updateFedField(fedID, map[string]any{"log_chat_id": logChatID})
}

func Fban(fedID string, userID, bannedBy int64, reason string) (*models.FederationBan, bool, error) {
	if GetFed(fedID) == nil {
		return nil, false, gorm.ErrRecordNotFound
	}
	if err := user.EnsureUserInDb(userID, "", ""); err != nil {
		return nil, false, err
	}
	reason = strings.TrimSpace(reason)
	row := models.FederationBan{
		FedID:    fedID,
		UserID:   userID,
		Reason:   reason,
		BannedBy: bannedBy,
	}
	// The insert decides created: of two fbans at once only one inserts, and
	// a cached read could be stale or miss the other.
	result := db.DB.Clauses(clause.OnConflict{
		Columns:   []clause.Column{{Name: "fed_id"}, {Name: "user_id"}},
		DoNothing: true,
	}).Create(&row)
	err := result.Error
	created := err == nil && result.RowsAffected > 0
	if err == nil && !created {
		err = db.DB.Model(&models.FederationBan{}).
			Where("fed_id = ? AND user_id = ?", fedID, userID).
			Updates(map[string]any{"reason": reason, "banned_by": bannedBy, "updated_at": time.Now()}).Error
	}
	if err != nil {
		log.Errorf("[Federations] Fban: %v", err)
		return nil, false, err
	}
	invalidateBan(fedID, userID)
	return &row, created, nil
}

func Unfban(fedID string, userID int64) error {
	result := db.DB.Where("fed_id = ? AND user_id = ?", fedID, userID).Delete(&models.FederationBan{})
	if result.Error != nil {
		log.Errorf("[Federations] Unfban: %v", result.Error)
		return result.Error
	}
	if result.RowsAffected == 0 {
		return gorm.ErrRecordNotFound
	}
	invalidateBan(fedID, userID)
	return nil
}

func GetFedBan(fedID string, userID int64) *models.FederationBan {
	return GetFedBanContext(context.Background(), fedID, userID)
}

func GetFedBanContext(ctx context.Context, fedID string, userID int64) *models.FederationBan {
	ban, err := GetFedBanE(ctx, fedID, userID)
	if err != nil {
		log.Errorf("[Federations] GetFedBan: %v", err)
		return nil
	}
	return ban
}

// GetFedBanE is GetFedBanContext that returns a failed lookup instead of nil.
// Results are cached per (fedID, userID), including a negative sentinel for a missing ban.
// Every ban or unban write must invalidate that key after the write succeeds.
func GetFedBanE(ctx context.Context, fedID string, userID int64) (*models.FederationBan, error) {
	result, err := cache.GetFromCacheOrLoad(ctx,
		FedBanProjection.Key(fedID, userID),
		cache.CacheTTLFederation,
		func(ctx context.Context) (models.FederationBan, error) {
			var row models.FederationBan
			err := db.GetRecordContext(ctx, &row, models.FederationBan{FedID: fedID, UserID: userID})
			if errors.Is(err, gorm.ErrRecordNotFound) {
				return models.FederationBan{UserID: missingBanUserID}, nil
			}
			if err != nil {
				return models.FederationBan{}, err
			}
			return row, nil
		},
	)
	if err != nil {
		return nil, err
	}
	if result.UserID == missingBanUserID {
		return nil, nil
	}
	return &result, nil
}

func FindBanInFedTree(fedID string, userID int64) (*models.FederationBan, string) {
	if ban := GetFedBan(fedID, userID); ban != nil {
		return ban, fedID
	}
	for _, subID := range ListSubscribedFedIDs(fedID) {
		if ban := GetFedBan(subID, userID); ban != nil {
			return ban, subID
		}
	}
	return nil, ""
}

// FindBanInFedTreeE is FindBanInFedTree for callers that must not act on a failed
// lookup: it returns the first lookup error instead of reading it as "not banned".
func FindBanInFedTreeE(ctx context.Context, fedID string, userID int64) (*models.FederationBan, string, error) {
	ban, err := GetFedBanE(ctx, fedID, userID)
	if err != nil {
		return nil, "", err
	}
	if ban != nil {
		return ban, fedID, nil
	}
	subIDs, err := listSubscribedFedIDs(ctx, fedID)
	if err != nil {
		return nil, "", err
	}
	for _, subID := range subIDs {
		ban, err := GetFedBanE(ctx, subID, userID)
		if err != nil {
			return nil, "", err
		}
		if ban != nil {
			return ban, subID, nil
		}
	}
	return nil, "", nil
}

func ListFedBans(fedID string) ([]models.FederationBan, error) {
	var rows []models.FederationBan
	if err := db.GetRecords(&rows, models.FederationBan{FedID: fedID}); err != nil {
		log.Errorf("[Federations] ListFedBans: %v", err)
		return nil, err
	}
	return rows, nil
}

func ListUserFedBans(userID int64) ([]models.FederationBan, error) {
	var rows []models.FederationBan
	if err := db.GetRecords(&rows, models.FederationBan{UserID: userID}); err != nil {
		log.Errorf("[Federations] ListUserFedBans: %v", err)
		return nil, err
	}
	return rows, nil
}

func SubscribeFed(subscriberFedID, targetFedID string) error {
	if subscriberFedID == targetFedID {
		return ErrSubSelf
	}
	if GetFed(subscriberFedID) == nil || GetFed(targetFedID) == nil {
		return gorm.ErrRecordNotFound
	}
	// The subscriber's row lock serializes its subscriptions: two that
	// counted the table at once could both pass the cap.
	err := db.DB.Transaction(func(tx *gorm.DB) error {
		if err := tx.Clauses(clause.Locking{Strength: "UPDATE"}).
			Where("fed_id = ?", subscriberFedID).
			Take(&models.Federation{}).Error; err != nil {
			return err
		}
		var subs []string
		if err := tx.Model(&models.FederationSub{}).
			Where("fed_id = ?", subscriberFedID).
			Pluck("subscribed_fed_id", &subs).Error; err != nil {
			return err
		}
		if slices.Contains(subs, targetFedID) {
			return ErrAlreadySub
		}
		if len(subs) >= maxFedSubs {
			return ErrSubLimit
		}
		return tx.Clauses(clause.OnConflict{
			Columns:   []clause.Column{{Name: "fed_id"}, {Name: "subscribed_fed_id"}},
			DoNothing: true,
		}).Create(&models.FederationSub{FedID: subscriberFedID, SubscribedFedID: targetFedID}).Error
	})
	if errors.Is(err, ErrAlreadySub) || errors.Is(err, ErrSubLimit) || errors.Is(err, gorm.ErrRecordNotFound) {
		return err
	}
	if err != nil {
		log.Errorf("[Federations] SubscribeFed: %v", err)
		return err
	}
	cache.DeleteCache(FedSubsProjection.Key(subscriberFedID))
	return nil
}

func UnsubscribeFed(subscriberFedID, targetFedID string) error {
	result := db.DB.Where("fed_id = ? AND subscribed_fed_id = ?", subscriberFedID, targetFedID).
		Delete(&models.FederationSub{})
	if result.Error != nil {
		log.Errorf("[Federations] UnsubscribeFed: %v", result.Error)
		return result.Error
	}
	if result.RowsAffected == 0 {
		return gorm.ErrRecordNotFound
	}
	cache.DeleteCache(FedSubsProjection.Key(subscriberFedID))
	return nil
}

func ListSubscribedFedIDs(subscriberFedID string) []string {
	ids, err := listSubscribedFedIDs(context.Background(), subscriberFedID)
	if err != nil {
		log.Errorf("[Federations] ListSubscribedFedIDs: %v", err)
		return nil
	}
	return ids
}

func listSubscribedFedIDs(ctx context.Context, subscriberFedID string) ([]string, error) {
	return listCachedColumnE(ctx,
		FedSubsProjection.Key(subscriberFedID),
		models.FederationSub{FedID: subscriberFedID},
		func(row models.FederationSub) string { return row.SubscribedFedID },
	)
}

// ChatsContainingUser returns the given chats whose known members include userID.
// The chat_members (user_id, chat_id) index serves the containment check.
// A failed query is returned, never read as "no chats", so callers cannot report
// a walk as done when it enforced nothing.
func ChatsContainingUser(userID int64, chatIDs []int64) ([]int64, error) {
	if len(chatIDs) == 0 {
		return nil, nil
	}
	out := make([]int64, 0, len(chatIDs))
	err := db.DB.Model(&models.ChatMember{}).
		Where("user_id = ? AND chat_id IN ?", userID, chatIDs).
		Order("chat_id").
		Pluck("chat_id", &out).Error
	if err != nil {
		return nil, fmt.Errorf("list chats containing user %d: %w", userID, err)
	}
	return out, nil
}

func ImportBans(fedID string, bans []models.FederationBan) (int, error) {
	if GetFed(fedID) == nil {
		return 0, gorm.ErrRecordNotFound
	}
	written := 0
	for _, ban := range bans {
		if ban.UserID <= 0 {
			continue
		}
		if _, _, err := Fban(fedID, ban.UserID, ban.BannedBy, ban.Reason); err != nil {
			return written, err
		}
		written++
	}
	return written, nil
}
