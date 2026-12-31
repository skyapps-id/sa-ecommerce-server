package model

import (
	"time"

	"github.com/shopspring/decimal"

	"sa-ecommerce/server/internal/entity"
)

type BackupResponse struct {
	Name      string    `json:"name"`
	Kind      string    `json:"kind" enums:"daily,manual,pre-wipe,pre-restore"`
	CreatedAt time.Time `json:"created_at"`
	Bytes     int64     `json:"bytes"`
	// Copied: object storage has it too.
	Copied bool `json:"copied"`
}

type DataJobResponse struct {
	ID     string `json:"id"`
	Kind   string `json:"kind" enums:"backup,purge,images"`
	Scope  string `json:"scope,omitempty" enums:"transactions,all"`
	Status string `json:"status" enums:"running,done,failed"`
	// Step says what a running job is doing.
	Step       string     `json:"step" enums:"backup,delete,copy"`
	StartedAt  time.Time  `json:"started_at"`
	FinishedAt *time.Time `json:"finished_at"`
	// Backup is the file made; for a purge, the one to restore from.
	Backup string `json:"backup,omitempty"`
	// Error is a business code.
	Error string `json:"error,omitempty"`
	// Images is for a job of that kind.
	Images *ImageMoveResponse `json:"images,omitempty"`
}

type ImageMoveResponse struct {
	Total int `json:"total"`
	Done  int `json:"done"`
	// Missing ones are linked to and nowhere to be found.
	Missing int `json:"missing"`
}

type BackupCopiesResponse struct {
	// Provider keeps the copies.
	Provider string `json:"provider" example:"r2"`
	Running  bool   `json:"running"`
	// Failed is about the last round, at At; null before the first.
	Failed bool       `json:"failed"`
	At     *time.Time `json:"at"`
}

type BackupListResponse struct {
	List []BackupResponse `json:"list"`
	// KeepDaily is how many daily backups stay; 0 when they are off.
	KeepDaily int `json:"keep_daily"`
	// Job is the last backup or purge, null when there was none.
	Job *DataJobResponse `json:"job"`
	// Copies in object storage, null when none are kept.
	Copies *BackupCopiesResponse `json:"copies"`
}

func ToDataJobResponse(j *entity.DataJob) *DataJobResponse {
	if j == nil {
		return nil
	}
	out := &DataJobResponse{ID: j.ID, Kind: string(j.Kind), Scope: string(j.Scope), Status: string(j.Status),
		Step: string(j.Step), StartedAt: j.StartedAt, FinishedAt: j.FinishedAt, Backup: j.Backup, Error: j.Error}
	if j.Kind == entity.DataJobImages {
		out.Images = &ImageMoveResponse{Total: j.Images.Total, Done: j.Images.Done, Missing: j.Images.Missing}
	}
	return out
}

func ToBackupListResponse(list []entity.Backup, keepDaily int, j *entity.DataJob, copies entity.BackupCopies) BackupListResponse {
	out := BackupListResponse{KeepDaily: keepDaily, Job: ToDataJobResponse(j), List: Each(list, func(b *entity.Backup) BackupResponse {
		return BackupResponse{Name: b.Name, Kind: string(b.Kind), CreatedAt: b.CreatedAt, Bytes: b.Bytes, Copied: copies.Names[b.Name]}
	})}
	if copies.Provider != "" {
		out.Copies = &BackupCopiesResponse{Provider: copies.Provider, Running: copies.Running, Failed: copies.Failed, At: copies.At}
	}
	return out
}

type PurgeCountResponse struct {
	Key  string `json:"key" enums:"orders,purchases,stock_documents,stock_movements,cash_entries,journals,delivery_trips,reviews,products,customers,suppliers,promotions"`
	Rows int64  `json:"rows"`
}

type PurgeCashResponse struct {
	Name    string          `json:"name"`
	Balance decimal.Decimal `json:"balance" swaggertype:"string"`
}

type PurgePreviewResponse struct {
	Counts []PurgeCountResponse `json:"counts"`
	// OpenOrders are paid or accepted, and not finished.
	OpenOrders int64 `json:"open_orders"`
	// Payable is owed to suppliers, Clearing waits at the payment gateway.
	Payable    decimal.Decimal     `json:"payable" swaggertype:"string"`
	Clearing   decimal.Decimal     `json:"clearing" swaggertype:"string"`
	StockCells int64               `json:"stock_cells"`
	StockValue decimal.Decimal     `json:"stock_value" swaggertype:"string"`
	Cash       []PurgeCashResponse `json:"cash"`
	// Bookkeeping has started, and will start over.
	Bookkeeping bool `json:"bookkeeping"`
}

func ToPurgePreviewResponse(p *entity.PurgePreview) PurgePreviewResponse {
	return PurgePreviewResponse{OpenOrders: p.OpenOrders, Payable: p.Payable, Clearing: p.Clearing, StockCells: p.StockCells,
		StockValue: p.StockValue, Bookkeeping: p.Bookkeeping,
		Counts: Each(p.Counts, func(c *entity.PurgeCount) PurgeCountResponse { return PurgeCountResponse{Key: c.Key, Rows: c.Rows} }),
		Cash: Each(p.Cash, func(c *entity.PurgeCash) PurgeCashResponse {
			return PurgeCashResponse{Name: c.Name, Balance: c.Balance}
		})}
}

// PurgeRequest: the last three choices are for transactions only.
type PurgeRequest struct {
	Scope        string `json:"scope" validate:"required" enums:"transactions,all"`
	KeepStock    bool   `json:"keep_stock"`
	KeepCash     bool   `json:"keep_cash"`
	ResetNumbers bool   `json:"reset_numbers"`
	// Password is the Owner's own.
	Password string `json:"password" validate:"required"`
	// StoreName typed in by hand.
	StoreName string `json:"store_name" validate:"required"`
}
