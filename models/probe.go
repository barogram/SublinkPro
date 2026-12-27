package models

import (
	"sublink/database"
)

type ProbeAgent struct {
	URL            string `json:"url" gorm:"size:512"`
	EncryptedToken string `json:"-"`
	ID             int    `json:"id" gorm:"primaryKey"`
	Name           string `json:"name" gorm:"size:100;uniqueIndex"`
	Digest         string `json:"-" gorm:"size:64;uniqueIndex"`
}

type ProbePolicy struct {
	ID           int   `json:"-" gorm:"primaryKey"`
	Agent        int   `json:"agent"`
	Timeout      int   `json:"timeout"`
	Parallel     int   `json:"parallel"`
	Download     bool  `json:"download"`
	Supplement   bool  `json:"supplement"`
	LastDownload int64 `json:"lastDownload"`
}

func ProbeAgents() ([]ProbeAgent, error) {
	var agents []ProbeAgent
	err := database.DB.Order("id").Find(&agents).Error
	return agents, err
}
func UpdateProbeURL(id int, url string) error {
	r := database.DB.Model(&ProbeAgent{}).Where("id = ?", id).Update("url", url)
	if r.Error != nil {
		return r.Error
	}
	if r.RowsAffected == 0 {
		return database.DB.First(&ProbeAgent{}, id).Error
	}
	return nil
}

func ReadProbeToken(id int) (string, error) {
	var a ProbeAgent
	if err := database.DB.First(&a, id).Error; err != nil {
		return "", err
	}
	return DecryptLocalSecret(a.EncryptedToken)
}

func CreateProbe(a *ProbeAgent) error { return database.DB.Create(a).Error }
func RemoveProbe(id int) error        { return database.DB.Delete(&ProbeAgent{}, id).Error }
func ProbeByDigest(d string) (ProbeAgent, error) {
	var a ProbeAgent
	err := database.DB.Where("digest = ?", d).Limit(1).Find(&a).Error
	return a, err
}
func ReadProbePolicy() (ProbePolicy, error) {
	p := ProbePolicy{ID: 1, Timeout: 7, Parallel: 4}
	err := database.DB.Limit(1).Find(&p).Error
	return p, err
}
func WriteProbePolicy(p ProbePolicy) error {
	p.ID = 1
	return database.DB.Save(&p).Error
}
func ReserveProbeDownload(now int64) bool {
	r := database.DB.Model(&ProbePolicy{}).Where("id = 1 AND last_download <= ?", now-48*3600).Update("last_download", now)
	return r.Error == nil && r.RowsAffected == 1
}
