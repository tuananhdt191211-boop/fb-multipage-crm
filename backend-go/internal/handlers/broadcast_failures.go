package handlers

import "strings"

type BroadcastFailure struct {
	Code   int    `json:"code"`
	Reason string `json:"reason"`
	Count  int    `json:"count"`
}

// Never expose stored Graph error text: old transport errors can contain a
// query string with a Page token or personal identifiers.
func broadcastReason(code int, message string) string {
	m := strings.ToLower(message)
	switch {
	case strings.Contains(m, "allowed window"), strings.Contains(m, "messaging window"), strings.Contains(m, "2018278"):
		return "window"
	case code == 190, code == 102, strings.Contains(m, "giải mã"):
		return "token"
	case strings.Contains(m, "psid"), code == 551:
		return "recipient"
	case strings.Contains(m, "không còn đủ"), strings.Contains(m, "dừng nhận"), strings.Contains(m, "đã nhận 1 tin"):
		return "consent"
	case strings.Contains(m, "tag"):
		return "tag"
	case code == 10, code == 200:
		return "permission"
	case code == 4, code == 17, code == 32, code == 613, code == 80006:
		return "rate"
	case code == 100:
		return "parameter"
	case code < 0, code >= 500:
		return "unconfirmed"
	case strings.Contains(m, "không tìm thấy"):
		return "missing"
	default:
		return "unknown"
	}
}

func (h *BroadcastHandler) loadFailures(list []BroadcastCampaign) error {
	indices := map[uint]int{}
	var ids []uint
	for i, c := range list {
		if c.FailedCount > 0 {
			indices[c.ID] = i
			ids = append(ids, c.ID)
		}
	}
	if len(ids) == 0 {
		return nil
	}
	var rows []struct {
		CampaignID   uint
		ErrorCode    int
		ErrorMessage string
		Total        int
	}
	if err := h.DB.Model(&BroadcastMessage{}).Select("campaign_id,error_code,error_message,COUNT(*) AS total").
		Where("campaign_id IN ? AND status = ?", ids, "failed").
		Group("campaign_id,error_code,error_message").Order("total DESC, error_code").Scan(&rows).Error; err != nil {
		return err
	}
	for _, r := range rows {
		i, ok := indices[r.CampaignID]
		if !ok {
			continue
		}
		failure := BroadcastFailure{Code: r.ErrorCode, Reason: broadcastReason(r.ErrorCode, r.ErrorMessage), Count: r.Total}
		found := false
		for j, f := range list[i].Failures {
			if f.Code == failure.Code && f.Reason == failure.Reason {
				list[i].Failures[j].Count += failure.Count
				found = true
				break
			}
		}
		if !found {
			list[i].Failures = append(list[i].Failures, failure)
		}
	}
	return nil
}
