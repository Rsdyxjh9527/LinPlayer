package localmedia

import (
	"fmt"
	"math"
	"strings"
	"time"
)

// SetRating 用户手改本地库条目评分（0–5，两位小数；0 = 清除评分并
// 取消手动标记，之后服务器补缺可再填）。手改后置 ManualRating，
// 重刮与服务器补缺都不得覆盖（applyJavMeta 不触碰 Rating，
// ApplyManualMatch 替换条目时保留）。
func SetRating(store *Store, serverID, itemID string, rating float64) (float64, bool, error) {
	serverID = strings.TrimSpace(serverID)
	itemID = strings.TrimSpace(itemID)
	if serverID == "" || itemID == "" {
		return 0, false, fmt.Errorf("缺少 server_id 或 item_id")
	}
	if math.IsNaN(rating) || rating < 0 || rating > 5 {
		return 0, false, fmt.Errorf("评分要在 0–5 之间")
	}
	rating = math.Round(rating*100) / 100
	manual := rating > 0
	found := false
	err := store.UpdateIndex(serverID, func(idx *MediaIndex) (bool, error) {
		if m, ok := idx.Movies[itemID]; ok {
			m.Rating = rating
			m.ManualRating = manual
			m.UpdatedAt = time.Now().Unix()
			found = true
			return true, nil
		}
		if ser, ok := idx.Series[itemID]; ok {
			ser.Rating = rating
			ser.ManualRating = manual
			ser.UpdatedAt = time.Now().Unix()
			found = true
			return true, nil
		}
		return false, nil
	})
	if err != nil {
		return 0, false, err
	}
	if !found {
		return 0, false, fmt.Errorf("条目不存在: %s", itemID)
	}
	return rating, manual, nil
}
