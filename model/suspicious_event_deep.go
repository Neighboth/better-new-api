package model

import (
	"fmt"
	"net"
	"strconv"
	"strings"
	"sync"
	"time"
)

// Known disposable/temporary email domains frequently abused for free-quota farming.
var disposableEmailDomains = map[string]bool{
	"mailinator.com":      true,
	"guerrillamail.com":   true,
	"guerrillamail.org":   true,
	"guerrillamail.net":   true,
	"guerrillamail.biz":   true,
	"sharklasers.com":     true,
	"grr.la":              true,
	"pokemail.net":        true,
	"spam4.me":            true,
	"tempmail.com":        true,
	"temp-mail.org":       true,
	"temp-mail.io":        true,
	"10minutemail.com":    true,
	"10minutemail.net":    true,
	"yopmail.com":         true,
	"yopmail.fr":          true,
	"yopmail.net":         true,
	"trashmail.com":       true,
	"trashmail.me":        true,
	"dispostable.com":     true,
	"maildrop.cc":         true,
	"getnada.com":         true,
	"nada.email":          true,
	"mohmal.com":          true,
	"throwawaymail.com":   true,
	"fakeinbox.com":       true,
	"mintemail.com":       true,
	"mailnesia.com":       true,
	"tempinbox.com":       true,
	"emailondeck.com":     true,
	"burnermail.io":       true,
	"moakt.com":           true,
	"getairmail.com":      true,
	"harakirimail.com":    true,
	"discard.email":       true,
	"tempmailo.com":       true,
	"internxt.com":        true,
	"inboxkitten.com":     true,
	"tmail.ws":            true,
	"dropmail.me":         true,
	"linshi-email.com":    true,
	"bccto.me":            true,
	"chacuo.net":          true,
}

// ipSubnetPrefix returns the /24 IPv4 prefix or /48 IPv6 prefix for subnet correlation.
func ipSubnetPrefix(rawIP string) string {
	ip := net.ParseIP(strings.TrimSpace(rawIP))
	if ip == nil {
		return ""
	}
	if v4 := ip.To4(); v4 != nil {
		return fmt.Sprintf("%d.%d.%d.", v4[0], v4[1], v4[2])
	}
	if v6 := ip.To16(); v6 != nil {
		return fmt.Sprintf("%02x%02x:%02x%02x:%02x%02x:", v6[0], v6[1], v6[2], v6[3], v6[4], v6[5])
	}
	return ""
}

// canonicalEmailKey normalizes Gmail/Googlemail/Outlook/Proton +aliases and Gmail dots
// so "a.b+2@gmail.com" and "ab@gmail.com" produce the exact same canonical inbox key.
func canonicalEmailKey(raw string) (canonical string, domain string, hadAlias bool) {
	addr := strings.ToLower(strings.TrimSpace(raw))
	parts := strings.Split(addr, "@")
	if len(parts) != 2 {
		return "", "", false
	}
	local, dom := parts[0], parts[1]
	if dom == "googlemail.com" {
		dom = "gmail.com"
	}
	if idx := strings.Index(local, "+"); idx >= 0 {
		hadAlias = true
		local = local[:idx]
	}
	if dom == "gmail.com" {
		noDots := strings.ReplaceAll(local, ".", "")
		if noDots != local {
			hadAlias = true
		}
		local = noDots
	}
	return local + "@" + dom, dom, hadAlias
}

type rollingEventWindow struct {
	timestamps []int64
	distinct   map[string]int64
}

var (
	deepRiskMu           sync.Mutex
	failedLoginByIP      = map[string]*rollingEventWindow{}
	tokenSubnetsByID     = map[int]map[string]int64{}
	userSubnetsByID      = map[int]map[string]int64{}
	redeemFailuresByKey  = map[string]*rollingEventWindow{}
	relayErrorsByUserKey = map[string]*rollingEventWindow{}
)

func pruneRollingWindow(w *rollingEventWindow, cutoff int64) {
	kept := w.timestamps[:0]
	for _, ts := range w.timestamps {
		if ts >= cutoff {
			kept = append(kept, ts)
		}
	}
	w.timestamps = kept
	for k, ts := range w.distinct {
		if ts < cutoff {
			delete(w.distinct, k)
		}
	}
}

// ObserveRegistrationForDeepRisk evaluates newly registered accounts against
// disposable email domains, canonical inbox aliasing (+tag/dot tricks),
// self-referral loops (same IP, /24 subnet, or canonical inbox), and /24 subnet signup bursts.
func ObserveRegistrationForDeepRisk(userId int, username string, email string, inviterId int, rawIP string) {
	if DB == nil || userId <= 0 {
		return
	}
	now := time.Now().Unix()
	ip := normalizeTrackingIP(rawIP)
	subnet := ipSubnetPrefix(ip)

	// 1. Disposable email & Gmail +alias / dot-trick duplicate inbox farming
	canonical, domain, hadAlias := canonicalEmailKey(email)
	if domain != "" {
		isDisposable := disposableEmailDomains[domain]
		var siblingUsers []User
		if hadAlias || isDisposable {
			var candidates []User
			_ = DB.Unscoped().Select("id, username, email").Where("id != ? AND email LIKE ?", userId, "%@"+domain).Limit(500).Find(&candidates).Error
			for _, cand := range candidates {
				candCanon, _, _ := canonicalEmailKey(cand.Email)
				if candCanon != "" && candCanon == canonical {
					siblingUsers = append(siblingUsers, cand)
				}
			}
		}
		if isDisposable || len(siblingUsers) > 0 {
			score := 55
			factors := []string{}
			notes := []string{}
			relIDs := []string{}
			relNames := []string{}
			if isDisposable {
				score += 10
				factors = append(factors, "disposable_email_domain")
				notes = append(notes, fmt.Sprintf("registered with disposable email domain (%s)", domain))
			}
			if len(siblingUsers) > 0 {
				score += 25
				factors = append(factors, "aliased_canonical_inbox_collision")
				for _, su := range siblingUsers {
					relIDs = append(relIDs, strconv.Itoa(su.Id))
					relNames = append(relNames, fmt.Sprintf("%s (#%d)", su.Username, su.Id))
				}
				notes = append(notes, fmt.Sprintf("canonical inbox (%s) matches existing account(s): %s", canonical, strings.Join(relNames, ", ")))
			}
			if score > 100 {
				score = 100
			}
			recordSuspiciousEventDedup(SuspiciousEvent{
				UserId:           userId,
				Username:         username,
				EventType:        SuspiciousEventDisposableEmail,
				Severity:         severityFromRiskScore(score),
				RiskScore:        score,
				RiskFactors:      strings.Join(factors, ","),
				IP:               ip,
				RelatedUserIds:   strings.Join(relIDs, ","),
				RelatedUsernames: strings.Join(relNames, ", "),
				Details:          fmt.Sprintf("Account %s (#%d) flagged for email farming | %s", username, userId, strings.Join(notes, "; ")),
				Status:           SuspiciousStatusOpen,
				CreatedAt:        now,
			}, now-24*3600)
		}
	}

	// 2. Referral / invite farming check (same IP, same /24 subnet, or same canonical inbox)
	if inviterId > 0 && inviterId != userId {
		var inviter User
		if DB.Unscoped().Select("id, username, email").Where("id = ?", inviterId).First(&inviter).Error == nil {
			var inviterActs []UserIPActivity
			_ = DB.Where("user_id = ?", inviterId).Order("last_seen_at DESC").Limit(20).Find(&inviterActs).Error
			sameIP := false
			sameSubnet := false
			for _, ia := range inviterActs {
				if ip != "" && ia.IP == ip {
					sameIP = true
					break
				}
				if subnet != "" && ipSubnetPrefix(ia.IP) == subnet {
					sameSubnet = true
				}
			}
			invCanon, _, _ := canonicalEmailKey(inviter.Email)
			sameCanonInbox := canonical != "" && invCanon != "" && canonical == invCanon
			if sameIP || sameSubnet || sameCanonInbox {
				score := 65
				factors := []string{}
				notes := []string{}
				if sameIP {
					score += 20
					factors = append(factors, "self_referral_same_ip")
					notes = append(notes, fmt.Sprintf("inviter %s (#%d) used exact same IP %s", inviter.Username, inviter.Id, ip))
				} else if sameSubnet {
					score += 10
					factors = append(factors, "self_referral_same_subnet")
					notes = append(notes, fmt.Sprintf("inviter %s (#%d) shares /24 subnet %s*", inviter.Username, inviter.Id, subnet))
				}
				if sameCanonInbox {
					score += 25
					factors = append(factors, "self_referral_same_inbox")
					notes = append(notes, fmt.Sprintf("inviter %s (#%d) shares canonical email inbox %s", inviter.Username, inviter.Id, canonical))
				}
				if score > 100 {
					score = 100
				}
				recordSuspiciousEventDedup(SuspiciousEvent{
					UserId:           userId,
					Username:         username,
					EventType:        SuspiciousEventReferralAbuse,
					Severity:         severityFromRiskScore(score),
					RiskScore:        score,
					RiskFactors:      strings.Join(factors, ","),
					IP:               ip,
					RelatedUserIds:   strconv.Itoa(inviter.Id),
					RelatedUsernames: fmt.Sprintf("%s (#%d)", inviter.Username, inviter.Id),
					Details:          fmt.Sprintf("Suspected referral farming between %s (#%d) and inviter %s (#%d) | %s", username, userId, inviter.Username, inviter.Id, strings.Join(notes, "; ")),
					Status:           SuspiciousStatusOpen,
					CreatedAt:        now,
				}, now-24*3600)
			}
		}
	}

	// 3. /24 subnet rapid multi-registration burst (catches residential proxy rotation)
	if subnet != "" && DB.Migrator().HasTable(&UserIPActivity{}) {
		var subnetSignups []UserIPActivity
		dayCutoff := now - 24*3600
		_ = DB.Where("ip LIKE ? AND action = ? AND first_seen_at >= ?", subnet+"%", "register", dayCutoff).
			Limit(30).Find(&subnetSignups).Error
		distinctUsers := map[int]string{}
		for _, act := range subnetSignups {
			if act.UserId != userId {
				distinctUsers[act.UserId] = act.Username
			}
		}
		if len(distinctUsers) >= 3 {
			relIDs := make([]string, 0, len(distinctUsers))
			relNames := make([]string, 0, len(distinctUsers))
			for uid, uname := range distinctUsers {
				relIDs = append(relIDs, strconv.Itoa(uid))
				relNames = append(relNames, fmt.Sprintf("%s (#%d)", uname, uid))
			}
			score := 65 + len(distinctUsers)*5
			if score > 95 {
				score = 95
			}
			recordSuspiciousEventDedup(SuspiciousEvent{
				UserId:           userId,
				Username:         username,
				EventType:        SuspiciousEventRapidSignupIP,
				Severity:         severityFromRiskScore(score),
				RiskScore:        score,
				RiskFactors:      "subnet_registration_burst_24h",
				IP:               ip,
				RelatedUserIds:   strings.Join(relIDs, ","),
				RelatedUsernames: strings.Join(relNames, ", "),
				Details:          fmt.Sprintf("%d accounts registered from subnet %s* within 24h (latest: %s #%d)", len(distinctUsers)+1, subnet, username, userId),
				Status:           SuspiciousStatusOpen,
				CreatedAt:        now,
			}, now-6*3600)
		}
	}
}

// ObserveFailedLoginForAbuse tracks failed password logins per IP over a 15-minute
// rolling window and flags credential stuffing / brute-force attacks.
func ObserveFailedLoginForAbuse(attemptedUsername string, rawIP string) {
	if DB == nil {
		return
	}
	ip := normalizeTrackingIP(rawIP)
	if ip == "" {
		return
	}
	now := time.Now().Unix()
	cutoff := now - 15*60
	uname := strings.ToLower(strings.TrimSpace(attemptedUsername))

	deepRiskMu.Lock()
	if len(failedLoginByIP) > 4096 {
		for k, v := range failedLoginByIP {
			pruneRollingWindow(v, cutoff)
			if len(v.timestamps) == 0 {
				delete(failedLoginByIP, k)
			}
		}
	}
	w := failedLoginByIP[ip]
	if w == nil {
		w = &rollingEventWindow{distinct: map[string]int64{}}
		failedLoginByIP[ip] = w
	}
	pruneRollingWindow(w, cutoff)
	w.timestamps = append(w.timestamps, now)
	if uname != "" {
		w.distinct[uname] = now
	}
	attempts := len(w.timestamps)
	distinctCount := len(w.distinct)
	deepRiskMu.Unlock()

	if attempts < 5 && distinctCount < 3 {
		return
	}
	score := 65
	factors := []string{"failed_login_burst"}
	if distinctCount >= 3 {
		score += 20
		factors = append(factors, "multi_account_credential_stuffing")
	}
	if attempts >= 10 {
		score += 10
		factors = append(factors, "high_velocity_bruteforce")
	}
	if score > 98 {
		score = 98
	}

	targetUserID := 0
	targetUsername := strings.TrimSpace(attemptedUsername)
	if targetUsername != "" {
		var u User
		if DB.Unscoped().Select("id, username").Where("username = ? OR email = ?", targetUsername, targetUsername).First(&u).Error == nil {
			targetUserID = u.Id
			targetUsername = u.Username
		}
	}
	recordSuspiciousEventDedup(SuspiciousEvent{
		UserId:      targetUserID,
		Username:    targetUsername,
		EventType:   SuspiciousEventCredentialStuffing,
		Severity:    severityFromRiskScore(score),
		RiskScore:   score,
		RiskFactors: strings.Join(factors, ","),
		IP:          ip,
		Details:     fmt.Sprintf("IP %s had %d failed login attempts across %d distinct username(s) in 15 minutes", ip, attempts, distinctCount),
		Status:      SuspiciousStatusOpen,
		CreatedAt:   now,
	}, now-15*60)
}

// ObserveAPIRequestForDeepRisk checks two real-time API abuse signals:
// 1. API token sharing across >= 4 distinct /24 subnets within 30 minutes.
// 2. Rapid IP/subnet hopping (>= 5 distinct /24 subnets for the same user in 15 minutes).
func ObserveAPIRequestForDeepRisk(userId int, username string, tokenId int, rawIP string) {
	if DB == nil || userId <= 0 {
		return
	}
	ip := normalizeTrackingIP(rawIP)
	subnet := ipSubnetPrefix(ip)
	if subnet == "" {
		return
	}
	now := time.Now().Unix()

	tokenSubnetCount := 0
	userSubnetCount := 0

	deepRiskMu.Lock()
	if tokenId > 0 {
		if len(tokenSubnetsByID) > 4096 {
			tokenSubnetsByID = map[int]map[string]int64{}
		}
		m := tokenSubnetsByID[tokenId]
		if m == nil {
			m = map[string]int64{}
			tokenSubnetsByID[tokenId] = m
		}
		tokCutoff := now - 30*60
		for k, ts := range m {
			if ts < tokCutoff {
				delete(m, k)
			}
		}
		m[subnet] = now
		tokenSubnetCount = len(m)
	}

	if len(userSubnetsByID) > 4096 {
		userSubnetsByID = map[int]map[string]int64{}
	}
	um := userSubnetsByID[userId]
	if um == nil {
		um = map[string]int64{}
		userSubnetsByID[userId] = um
	}
	uCutoff := now - 15*60
	for k, ts := range um {
		if ts < uCutoff {
			delete(um, k)
		}
	}
	um[subnet] = now
	userSubnetCount = len(um)
	deepRiskMu.Unlock()

	if tokenId > 0 && tokenSubnetCount >= 4 {
		score := 60 + (tokenSubnetCount-3)*8
		if score > 92 {
			score = 92
		}
		recordSuspiciousEventDedup(SuspiciousEvent{
			UserId:      userId,
			Username:    username,
			EventType:   SuspiciousEventTokenIPSharing,
			Severity:    severityFromRiskScore(score),
			RiskScore:   score,
			RiskFactors: "api_key_multi_subnet_sharing",
			IP:          ip,
			Details:     fmt.Sprintf("API token #%d for %s (#%d) used concurrently from %d distinct /24 subnets within 30 minutes (possible key leak/resale)", tokenId, username, userId, tokenSubnetCount),
			Status:      SuspiciousStatusOpen,
			CreatedAt:   now,
		}, now-30*60)
	}

	if userSubnetCount >= 5 {
		score := 55 + (userSubnetCount-4)*8
		if score > 90 {
			score = 90
		}
		recordSuspiciousEventDedup(SuspiciousEvent{
			UserId:      userId,
			Username:    username,
			EventType:   SuspiciousEventRapidIPHopping,
			Severity:    severityFromRiskScore(score),
			RiskScore:   score,
			RiskFactors: "rapid_multi_subnet_hopping",
			IP:          ip,
			Details:     fmt.Sprintf("Account %s (#%d) rotated across %d distinct /24 subnets within 15 minutes (possible proxy farm or account sharing)", username, userId, userSubnetCount),
			Status:      SuspiciousStatusOpen,
			CreatedAt:   now,
		}, now-30*60)
	}
}

// ObserveRedemptionFailureForAbuse detects redemption code brute-forcing (>= 5 failed attempts in 15 min).
func ObserveRedemptionFailureForAbuse(userId int, username string, rawIP string) {
	if DB == nil {
		return
	}
	ip := normalizeTrackingIP(rawIP)
	key := fmt.Sprintf("u:%d|ip:%s", userId, ip)
	now := time.Now().Unix()
	cutoff := now - 15*60

	deepRiskMu.Lock()
	if len(redeemFailuresByKey) > 4096 {
		redeemFailuresByKey = map[string]*rollingEventWindow{}
	}
	w := redeemFailuresByKey[key]
	if w == nil {
		w = &rollingEventWindow{distinct: map[string]int64{}}
		redeemFailuresByKey[key] = w
	}
	pruneRollingWindow(w, cutoff)
	w.timestamps = append(w.timestamps, now)
	count := len(w.timestamps)
	deepRiskMu.Unlock()

	if count < 5 {
		return
	}
	score := 65 + (count-5)*5
	if score > 95 {
		score = 95
	}
	recordSuspiciousEventDedup(SuspiciousEvent{
		UserId:      userId,
		Username:    username,
		EventType:   SuspiciousEventRedemptionAbuse,
		Severity:    severityFromRiskScore(score),
		RiskScore:   score,
		RiskFactors: "redemption_code_bruteforce",
		IP:          ip,
		Details:     fmt.Sprintf("Account %s (#%d) submitted %d invalid/failed redemption codes from IP %s within 15 minutes", username, userId, count, ip),
		Status:      SuspiciousStatusOpen,
		CreatedAt:   now,
	}, now-15*60)
}

// ObserveRelayClientErrorBurst flags high-frequency 400/401/403/429 probing bursts (>= 25 in 5 min).
func ObserveRelayClientErrorBurst(userId int, username string, rawIP string, statusCode int) {
	if DB == nil || userId <= 0 {
		return
	}
	if statusCode != 400 && statusCode != 401 && statusCode != 403 && statusCode != 429 {
		return
	}
	ip := normalizeTrackingIP(rawIP)
	key := fmt.Sprintf("u:%d|ip:%s", userId, ip)
	now := time.Now().Unix()
	cutoff := now - 5*60

	deepRiskMu.Lock()
	if len(relayErrorsByUserKey) > 4096 {
		relayErrorsByUserKey = map[string]*rollingEventWindow{}
	}
	w := relayErrorsByUserKey[key]
	if w == nil {
		w = &rollingEventWindow{distinct: map[string]int64{}}
		relayErrorsByUserKey[key] = w
	}
	pruneRollingWindow(w, cutoff)
	w.timestamps = append(w.timestamps, now)
	w.distinct[strconv.Itoa(statusCode)] = now
	count := len(w.timestamps)
	deepRiskMu.Unlock()

	if count < 25 {
		return
	}
	score := 55 + (count-25)/2
	if score > 88 {
		score = 88
	}
	recordSuspiciousEventDedup(SuspiciousEvent{
		UserId:      userId,
		Username:    username,
		EventType:   SuspiciousEventErrorBurstProbing,
		Severity:    severityFromRiskScore(score),
		RiskScore:   score,
		RiskFactors: "high_frequency_client_error_burst",
		IP:          ip,
		Details:     fmt.Sprintf("Account %s (#%d) generated %d HTTP 4xx/429 errors from IP %s in 5 minutes (possible scraping/automated probing)", username, userId, count, ip),
		Status:      SuspiciousStatusOpen,
		CreatedAt:   now,
	}, now-15*60)
}
