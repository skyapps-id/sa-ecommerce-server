package entity

import (
	"time"

	"github.com/shopspring/decimal"
)

// BackupKind is why a backup was made (RFC 0025 §2).
type BackupKind string

const (
	BackupDaily  BackupKind = "daily"
	BackupManual BackupKind = "manual"
	// BackupPreWipe is made before data is deleted, BackupPreRestore before it
	// is replaced.
	BackupPreWipe    BackupKind = "pre-wipe"
	BackupPreRestore BackupKind = "pre-restore"
)

// Backup is one backup file.
type Backup struct {
	Name      string
	Kind      BackupKind
	CreatedAt time.Time
	Bytes     int64
}

// PurgeScope is how much a purge deletes (RFC 0025 §3).
type PurgeScope string

const (
	PurgeTransactions PurgeScope = "transactions"
	PurgeAll          PurgeScope = "all"
)

// PurgeOptions apply to PurgeTransactions; PurgeAll starts from nothing.
type PurgeOptions struct {
	Scope PurgeScope
	// KeepStock and KeepCash carry today's balances over as opening balances.
	KeepStock bool
	KeepCash  bool
	// ResetNumbers starts document numbers over.
	ResetNumbers bool
}

type PurgeCount struct {
	Key  string
	Rows int64
}

type PurgeCash struct {
	Name    string
	Balance decimal.Decimal
}

// PurgePreview is what a purge would delete, and what would be lost with it.
type PurgePreview struct {
	Counts []PurgeCount
	// OpenOrders are paid or accepted, and not finished.
	OpenOrders int64
	// Payable is owed to suppliers, Clearing waits at the payment gateway: both
	// are forgotten.
	Payable    decimal.Decimal
	Clearing   decimal.Decimal
	StockCells int64
	StockValue decimal.Decimal
	Cash       []PurgeCash
	// Bookkeeping starts over with an opening balance.
	Bookkeeping bool
}

type DataJobKind string

const (
	DataJobBackup DataJobKind = "backup"
	DataJobPurge  DataJobKind = "purge"
	// DataJobImages moves images to where new ones go (RFC 0026).
	DataJobImages DataJobKind = "images"
)

type DataJobStatus string

const (
	DataJobRunning DataJobStatus = "running"
	DataJobDone    DataJobStatus = "done"
	DataJobFailed  DataJobStatus = "failed"
)

type DataJobStep string

const (
	DataStepBackup DataJobStep = "backup"
	DataStepDelete DataJobStep = "delete"
	DataStepCopy   DataJobStep = "copy"
)

// DataJob is a backup or purge at work. It outlives the request that asked for
// it: a backup may take longer than a proxy waits.
type DataJob struct {
	ID         string
	Kind       DataJobKind
	Scope      PurgeScope
	Status     DataJobStatus
	Step       DataJobStep
	StartedAt  time.Time
	FinishedAt *time.Time
	// Backup is the file made; for a purge, the one that undoes it.
	Backup string
	// Error is a business code.
	Error string
	// Images is how far moving them is.
	Images ImageMove
}

// ImageMove counts images. Missing ones are linked to and nowhere to be found.
type ImageMove struct {
	Total   int
	Done    int
	Missing int
}

// BackupCopies are the backups kept elsewhere too, as far as this server knows.
type BackupCopies struct {
	Provider string
	Names    map[string]bool
	Running  bool
	// Failed is about the last round, at At.
	Failed bool
	At     *time.Time
}

// StockCell is what one place holds of a variant, at one cost: a FIFO layer,
// or everything at the average cost.
type StockCell struct {
	WarehouseID string
	VariantID   string
	BatchID     *string
	UnitID      string
	Qty         decimal.Decimal
	UnitCost    decimal.Decimal
}
