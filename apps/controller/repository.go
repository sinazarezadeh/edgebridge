package main

// Repository boundaries keep the reconciliation and HTTP layers independent
// from persistence. Store is the development implementation; Postgres is the
// production implementation target.
type ServiceRepository interface {
	ListServices() ([]Service, error)
	GetService(id string) (Service, error)
	SaveService(Service) error
	DeleteService(id string) error
}
type JobRepository interface {
	ListJobs() ([]Job, error)
	SaveJob(Job) error
}
type AuditRepository interface {
	ListAuditLogs() ([]AuditLog, error)
	SaveAuditLog(AuditLog) error
}
type DomainRepository interface {
	ListDomains() ([]string, error)
	SaveDomain(string) error
	DeleteDomain(string) error
}
type HostServiceActionRepository interface {
	ListPendingHostServiceActions(agentID string) ([]HostServiceAction, error)
	GetHostServiceAction(agentID, serviceName string) (HostServiceAction, error)
	SaveHostServiceAction(HostServiceAction) error
}

type Provisioner interface {
	Validate(Service) error
	Provision(Service) error
	Suspend(Service) error
	Delete(Service) error
}
