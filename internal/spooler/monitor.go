package spooler

import (
	"log"
	"sync"
	"syscall"
	"time"
	"unsafe"

	"golang.org/x/sys/windows"
)

type SpoolerMonitor struct {
	db            DatabaseStore
	running       bool
	mu            sync.Mutex
	stopCh        chan struct{}
	printerCache  map[string]bool
	jobOwners     map[uint32]string
}

func NewMonitor(db DatabaseStore) *SpoolerMonitor {
	return &SpoolerMonitor{
		db:           db,
		stopCh:       make(chan struct{}),
		printerCache: make(map[string]bool),
		jobOwners:    make(map[uint32]string),
	}
}

func (m *SpoolerMonitor) Start() error {
	m.mu.Lock()
	if m.running {
		m.mu.Unlock()
		return nil
	}
	m.running = true
	m.mu.Unlock()

	go m.monitorLoop()
	return nil
}

func (m *SpoolerMonitor) Stop() {
	m.mu.Lock()
	defer m.mu.Unlock()
	if !m.running {
		return
	}
	m.running = false
	close(m.stopCh)
}

func (m *SpoolerMonitor) monitorLoop() {
	refreshTicker := time.NewTicker(1 * time.Second)
	defer refreshTicker.Stop()

	m.fullRefresh()

	var hServer syscall.Handle
	namePtr, err := windows.UTF16PtrFromString("")
	if err == nil {
		r1, _, _ := procOpenPrinterW.Call(
			uintptr(unsafe.Pointer(namePtr)),
			uintptr(unsafe.Pointer(&hServer)),
			0,
		)
		if r1 != 0 {
			defer ClosePrinter(hServer)
		} else {
			hServer = 0
		}
	}

	if hServer != 0 {
		go m.notificationLoop(hServer)
	}

	for {
		select {
		case <-m.stopCh:
			return
		case <-refreshTicker.C:
			m.fullRefresh()
		}
	}
}

func (m *SpoolerMonitor) notificationLoop(hServer syscall.Handle) {
	hChange, err := FindFirstPrinterChangeNotification(
		hServer,
		PRINTER_CHANGE_ALL,
		0,
	)
	if err != nil {
		log.Printf("Error setting up change notification: %v; using polling only", err)
		return
	}
	defer FindClosePrinterChangeNotification(hChange)

	for {
		select {
		case <-m.stopCh:
			return
		default:
		}

		result := WaitForSingleObject(hChange, 5000)
		if result != 0 {
			continue
		}

		var dwChange uint32
		var pInfo unsafe.Pointer
		if err := FindNextPrinterChangeNotification(hChange, &dwChange, nil, &pInfo); err != nil {
			log.Printf("Error in FindNextPrinterChangeNotification: %v", err)
			continue
		}

		m.processNotificationInfo(pInfo, dwChange)

		if pInfo != nil {
			FreePrinterNotifyInfo(pInfo)
		}
	}
}

func (m *SpoolerMonitor) processNotificationInfo(pInfo unsafe.Pointer, dwChange uint32) {
	notifiedJobs := make(map[uint32]bool)

	if pInfo != nil {
		parsed := parseNotifyInfo(pInfo)
		for _, entry := range parsed {
			if entry.JobID != 0 {
				notifiedJobs[entry.JobID] = true
				if entry.PrinterName != "" {
					m.mu.Lock()
					m.jobOwners[entry.JobID] = entry.PrinterName
					m.mu.Unlock()
				}
			}
		}
	}

	if len(notifiedJobs) > 0 {
		log.Printf("Spooler change: flags=0x%08X, jobs=%v", dwChange, notifiedJobs)

		printers, _ := EnumPrintersAll()

		for jobID := range notifiedJobs {
			m.mu.Lock()
			printerName, known := m.jobOwners[jobID]
			m.mu.Unlock()

			var printerNameFound string
			var job *PrintJob
			var err error

			if known {
				job, err = GetJobByID(printerName, jobID)
				if err == nil && job != nil {
					printerNameFound = printerName
				}
			}

			if job == nil {
				for _, p := range printers {
					job, err = GetJobByID(p.Name, jobID)
					if err == nil && job != nil {
						printerNameFound = p.Name
						m.mu.Lock()
						m.jobOwners[jobID] = p.Name
						m.mu.Unlock()
						break
					}
				}
			}

			if job == nil || printerNameFound == "" {
				continue
			}

			m.db.UpsertJob(*job)
			log.Printf("Job detectado: %d en %s - %s (%d paginas)", jobID, printerNameFound, job.Document, job.TotalPages)
		}
	}

	if dwChange&(PRINTER_CHANGE_ADD_JOB|PRINTER_CHANGE_DELETE_JOB) != 0 {
		time.Sleep(200 * time.Millisecond)
		m.fullRefresh()
	}
}

func (m *SpoolerMonitor) fullRefresh() {
	defer func() {
		if r := recover(); r != nil {
			log.Printf("Recovered from panic in fullRefresh: %v", r)
		}
	}()

	printers, err := EnumPrintersAll()
	if err != nil {
		log.Printf("Error enumerating printers: %v", err)
		return
	}

	currentPrinters := make(map[string]bool)

	for _, p := range printers {
		currentPrinters[p.Name] = true
		if err := m.db.UpsertPrinter(p); err != nil {
			log.Printf("Error upserting printer %s: %v", p.Name, err)
		}
	}

	existingNames, err := m.db.GetPrinterNames()
	if err != nil {
		log.Printf("Error getting printer names from DB: %v", err)
	} else {
		for _, name := range existingNames {
			if !currentPrinters[name] {
				m.db.DeletePrinter(name)
			}
		}
	}

	m.printerCache = currentPrinters

	for _, p := range printers {
		m.refreshPrinterJobs(p.Name)
	}
}

func (m *SpoolerMonitor) refreshPrinterJobs(printerName string) {
	defer func() {
		if r := recover(); r != nil {
			log.Printf("Recovered from panic in refreshPrinterJobs(%s): %v", printerName, r)
		}
	}()

	jobs, err := EnumJobsForPrinter(printerName)
	if err != nil {
		return
	}

	existingJobs, err := m.db.GetJobIDs(printerName)
	if err != nil {
		existingJobs = make(map[uint32]bool)
	}

	currentJobs := make(map[uint32]bool)

	for _, job := range jobs {
		currentJobs[job.JobID] = true
		m.mu.Lock()
		m.jobOwners[job.JobID] = printerName
		m.mu.Unlock()

		if err := m.db.UpsertJob(job); err != nil {
			log.Printf("Error upserting job %d: %v", job.JobID, err)
		}
	}

	for jobID := range existingJobs {
		if !currentJobs[jobID] {
			finalJob, err := GetJobByID(printerName, jobID)
			if err == nil && finalJob != nil {
				m.db.UpsertJob(*finalJob)
				m.mu.Lock()
				delete(m.jobOwners, jobID)
				m.mu.Unlock()
			} else {
				m.db.MarkJobCompleted(jobID, printerName, 0, 0, true, 0, "USD")
			}
		}
	}
}

func (m *SpoolerMonitor) IsRunning() bool {
	m.mu.Lock()
	defer m.mu.Unlock()
	return m.running
}
