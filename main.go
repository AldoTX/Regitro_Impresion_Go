package main

import (
	"context"
	"flag"
	"fmt"
	"io"
	"log"
	"os"
	"os/signal"
	"path/filepath"
	"syscall"
	"time"

	"controlImpresoras/internal/api"
	"controlImpresoras/internal/database"
	"controlImpresoras/internal/pricing"
	"controlImpresoras/internal/registration"
	"controlImpresoras/internal/spooler"
	"controlImpresoras/internal/web"

	"golang.org/x/sys/windows/svc"
	"golang.org/x/sys/windows/svc/mgr"
)

const (
	serviceName     = "ControlImpresoras"
	dbFileName      = "control_impresoras.db"
	logFileName     = "control_impresoras.log"
	appVersion      = "1.0.0"
	defaultAPIBase  = "https://puntoventatx.ddns.net/Inventario/ControlImpresoras/api.php"
)

var (
	port        = flag.Int("port", 8080, "Puerto del servidor web")
	dbPath      = flag.String("db", "", "Ruta de la base de datos SQLite (default: directorio del exe)")
	logPath     = flag.String("log", "", "Ruta del archivo de log (default: junto al exe)")
	apiURL      = flag.String("api", defaultAPIBase, "URL base de la API del POS")
	apiToken    = flag.String("api-token", "", "[Obsoleto] el token se obtiene del servidor")
	apiInsecure = flag.Bool("api-insecure", false, "Omitir verificacion TLS del POS (workaround para certificados expirados/auto-firmados)")
	rulesPath   = flag.String("rules", "", "Ruta del archivo de reglas de pricing JSON")
	doInstall   = flag.Bool("install", false, "Instalar como servicio de Windows (registra en POS)")
	doUninstall = flag.Bool("uninstall", false, "Desinstalar servicio de Windows")
	doBind      = flag.Bool("bind", false, "Vincular este equipo con el POS (modo interactivo, no servicio)")
	quiet       = flag.Bool("quiet", false, "Suprimir salida a consola durante install/uninstall")
	showDBPath  = flag.Bool("show-db-path", false, "Imprime la ruta del archivo SQLite que se usaria y sale")
	resetBind   = flag.Bool("reset-bind", false, "Borra la vinculacion local (client_identity) y todas las api_keys, luego re-vincula. Usar si la vinculacion quedo inconsistente.")
)

func main() {
	flag.Parse()

	if *showDBPath {
		exePath, _ := os.Executable()
		exeDir := filepath.Dir(exePath)
		dbFile := *dbPath
		if dbFile == "" {
			dbFile = filepath.Join(exeDir, dbFileName)
		}
		abs, _ := filepath.Abs(dbFile)
		fmt.Println(abs)
		return
	}

	if *doInstall {
		if err := runInstall(); err != nil {
			log.Fatalf("Error instalando servicio: %v", err)
		}
		return
	}

	if *doUninstall {
		if err := removeService(); err != nil {
			log.Fatalf("Error desinstalando servicio: %v", err)
		}
		return
	}

	if *doBind {
		if err := runInteractiveBind(); err != nil {
			log.Fatalf("Error vinculando: %v", err)
		}
		return
	}

	isSvc, err := svc.IsWindowsService()
	if err != nil {
		log.Fatalf("Error detectando servicio: %v", err)
	}

	exePath, _ := os.Executable()
	exeDir := filepath.Dir(exePath)

	dbFile := *dbPath
	if dbFile == "" {
		dbFile = filepath.Join(exeDir, dbFileName)
	}
	if *logPath == "" {
		*logPath = filepath.Join(exeDir, logFileName)
	}
	rulesFile := *rulesPath
	if rulesFile == "" {
		rulesFile = filepath.Join(exeDir, "pricing_rules.json")
	}

	if isSvc {
		if err := setupFileLogging(*logPath); err != nil {
			log.Printf("No se pudo crear archivo de log: %v", err)
		}
		log.Printf("===========================================")
		log.Printf(" Servicio ControlImpresoras iniciando")
		log.Printf("   DB:    %s", dbFile)
		log.Printf("   Log:   %s", *logPath)
		log.Printf("   API:   %s", *apiURL)
		log.Printf("   Rules: %s", rulesFile)
		log.Printf("===========================================")
		runService(dbFile, rulesFile)
	} else {
		log.SetOutput(os.Stdout)
		log.SetFlags(log.LstdFlags)
		log.Printf("===========================================")
		log.Printf(" Control de Impresoras - modo directo")
		log.Printf("   Dashboard: http://localhost:%d", *port)
		log.Printf("   Base de datos: %s", dbFile)
		log.Printf("   API: %s", *apiURL)
		log.Printf("===========================================")
		runDirect(dbFile, rulesFile)
	}
}

func setupFileLogging(path string) error {
	dir := filepath.Dir(path)
	if err := os.MkdirAll(dir, 0755); err != nil {
		return err
	}
	f, err := os.OpenFile(path, os.O_CREATE|os.O_WRONLY|os.O_APPEND, 0644)
	if err != nil {
		return err
	}
	log.SetOutput(io.MultiWriter(f, os.Stderr))
	log.SetFlags(log.LstdFlags | log.Lshortfile)
	return nil
}

// runInstall: 1) abre DB 2) ejecuta el flujo de vinculacion
// (falla si el servidor no responde) 3) registra el binario como
// Windows Service 4) imprime resumen.
func runInstall() error {
	if !*quiet {
		log.SetOutput(os.Stdout)
		log.SetFlags(log.LstdFlags)
	}

	exePath, err := os.Executable()
	if err != nil {
		return fmt.Errorf("ruta del ejecutable: %w", err)
	}
	exeDir := filepath.Dir(exePath)

	dbFile := *dbPath
	if dbFile == "" {
		dbFile = filepath.Join(exeDir, dbFileName)
	}
	logFile := *logPath
	if logFile == "" {
		logFile = filepath.Join(exeDir, logFileName)
	}
	rulesFile := *rulesPath
	if rulesFile == "" {
		rulesFile = filepath.Join(exeDir, "pricing_rules.json")
	}

	if err := setupFileLogging(logFile); err != nil {
		log.Printf("Aviso: no se pudo crear archivo de log: %v", err)
	}

	log.Printf("[install] abriendo base de datos: %s", dbFile)
	db, err := database.New(dbFile)
	if err != nil {
		return fmt.Errorf("abrir DB: %w", err)
	}
	defer db.Close()
	apiClient := newAPIClient(*apiURL, "")

	flow := &registration.Flow{
		DB:         db,
		API:        apiClient,
		BaseURL:    *apiURL,
		AppVersion: appVersion,
	}

	ctx, cancel := context.WithTimeout(context.Background(), 60*time.Second)
	defer cancel()

	log.Printf("[install] vinculando con POS: %s", *apiURL)
	res, err := flow.Run(ctx)
	if err != nil {
		return fmt.Errorf("vinculacion con POS fallo: %w", err)
	}
	log.Printf("[install] dispositivo id=%d token=ok (existente=%v)",
		res.Dispositivo.IDDispositivo, res.Dispositivo.Existente)
	log.Printf("[install] impresoras: %d detectadas, %d nuevas, %d reutilizadas",
		len(res.Impresoras), res.ImpresorasNuevas, res.ImpresorasReusadas)

	log.Printf("[install] registrando como Windows Service...")
	if err := installWindowsService(exePath, dbFile, logFile, rulesFile); err != nil {
		return fmt.Errorf("registrar servicio: %w", err)
	}

	fmt.Println("============================================================")
	fmt.Printf(" Servicio instalado y vinculado al POS.\n")
	fmt.Printf(" - Dispositivo ID: %d\n", res.Dispositivo.IDDispositivo)
	fmt.Printf(" - Impresoras:     %d (nuevas: %d, reusadas: %d)\n",
		len(res.Impresoras), res.ImpresorasNuevas, res.ImpresorasReusadas)
	fmt.Printf(" - Dashboard:      http://localhost:%d\n", *port)
	fmt.Printf(" - Log:            %s\n", logFile)
	fmt.Println(" Inicia con: net start ControlImpresoras")
	fmt.Println("============================================================")
	return nil
}

func installWindowsService(exePath, dbFile, logFile, rulesFile string) error {
	args := []string{
		fmt.Sprintf("-db=%s", dbFile),
		fmt.Sprintf("-log=%s", logFile),
		fmt.Sprintf("-api=%s", *apiURL),
		fmt.Sprintf("-rules=%s", rulesFile),
	}
	if *port != 8080 {
		args = append(args, fmt.Sprintf("-port=%d", *port))
	}

	m, err := mgr.Connect()
	if err != nil {
		return fmt.Errorf("conexion al SCM: %w", err)
	}
	defer m.Disconnect()

	s, err := m.CreateService(serviceName, exePath,
		mgr.Config{
			ServiceType:      0x00000010,
			StartType:        mgr.StartAutomatic,
			ErrorControl:     mgr.ErrorNormal,
			DisplayName:      "Control de Impresoras",
			Description:      "Monitorea trabajos de impresion y sincroniza con el POS remoto",
			ServiceStartName: "LocalSystem",
		},
		args...,
	)
	if err != nil {
		return fmt.Errorf("crear servicio: %w", err)
	}
	return s.Close()
}

func removeService() error {
	m, err := mgr.Connect()
	if err != nil {
		return fmt.Errorf("conexion al SCM: %w", err)
	}
	defer m.Disconnect()

	s, err := m.OpenService(serviceName)
	if err != nil {
		return fmt.Errorf("servicio no encontrado (ya desinstalado?): %w", err)
	}
	defer s.Close()

	_, err = s.Control(svc.Stop)
	if err != nil {
		log.Printf("Aviso: no se pudo detener el servicio: %v", err)
	}
	time.Sleep(2 * time.Second)
	return s.Delete()
}

// runInteractiveBind: ejecutado por el operador con `-bind` (o desde
// el dashboard con POST /api/bind/register). Idempotente.
func runInteractiveBind() error {
	log.SetOutput(os.Stdout)
	log.SetFlags(log.LstdFlags)

	exePath, _ := os.Executable()
	exeDir := filepath.Dir(exePath)
	dbFile := *dbPath
	if dbFile == "" {
		dbFile = filepath.Join(exeDir, dbFileName)
	}

	db, err := database.New(dbFile)
	if err != nil {
		return fmt.Errorf("abrir DB: %w", err)
	}
	defer db.Close()

	if *resetBind {
		fmt.Println("[reset-bind] Borrando vinculacion local previa...")
		n, _ := db.DeleteClientIdentity()
		fmt.Printf("[reset-bind] client_identity: %d fila(s) eliminada(s)\n", n)
		_, _ = db.DB().Exec("DELETE FROM printer_api_keys")
		fmt.Println("[reset-bind] printer_api_keys: todas eliminadas")
	}

	apiClient := newAPIClient(*apiURL, "")
	flow := &registration.Flow{
		DB:         db,
		API:        apiClient,
		BaseURL:    *apiURL,
		AppVersion: appVersion,
	}

	ctx, cancel := context.WithTimeout(context.Background(), 60*time.Second)
	defer cancel()

	res, err := flow.Run(ctx)
	if err != nil {
		return err
	}
	fmt.Printf("Dispositivo ID: %d (existente=%v)\n", res.Dispositivo.IDDispositivo, res.Dispositivo.Existente)
	fmt.Printf("Impresoras:     %d (nuevas=%d, reusadas=%d)\n",
		len(res.Impresoras), res.ImpresorasNuevas, res.ImpresorasReusadas)
	return nil
}

// ===== Servicio Windows =====

type serviceHandler struct {
	dbFile    string
	rulesFile string
	db        *database.DB
	mon       *spooler.SpoolerMonitor
	srv       *web.Server
	apiClient *api.Client
	pricing   *pricing.PricingRules
	flow      *registration.Flow
	queue     *registration.QueueWorker
}

func (h *serviceHandler) Execute(args []string, req <-chan svc.ChangeRequest, status chan<- svc.Status) (bool, uint32) {
	log.Printf("Execute llamado, iniciando componentes...")
	status <- svc.Status{State: svc.StartPending}

	if err := h.startup(); err != nil {
		log.Printf("ERROR iniciando: %v", err)
		status <- svc.Status{State: svc.Stopped, Win32ExitCode: 1}
		return false, 1
	}

	log.Printf("Componentes iniciados. Servicio RUNNING en puerto %d", *port)
	status <- svc.Status{State: svc.Running, Accepts: svc.AcceptStop | svc.AcceptShutdown}

	for c := range req {
		switch c.Cmd {
		case svc.Interrogate:
			status <- c.CurrentStatus
		case svc.Stop, svc.Shutdown:
			log.Println("Servicio deteniendose...")
			status <- svc.Status{State: svc.StopPending}
			h.shutdown()
			status <- svc.Status{State: svc.Stopped}
			return false, 0
		default:
			log.Printf("Comando SCM no esperado: %d", c.Cmd)
		}
	}
	return false, 0
}

func (h *serviceHandler) startup() error {
	db, err := database.New(h.dbFile)
	if err != nil {
		return fmt.Errorf("base de datos: %w", err)
	}
	h.db = db

	rules := pricing.LoadRulesOrDefault(h.rulesFile)
	h.pricing = rules
	log.Printf("Reglas de pricing cargadas: %d reglas", len(rules.Rules))

	monitor := spooler.NewMonitor(db)
	if err := monitor.Start(); err != nil {
		db.Close()
		return fmt.Errorf("monitor: %w", err)
	}
	h.mon = monitor

	h.apiClient = newAPIClient(*apiURL, *apiToken)
	h.flow = &registration.Flow{
		DB:         db,
		API:        h.apiClient,
		BaseURL:    *apiURL,
		AppVersion: appVersion,
	}

	if registered, _ := h.flow.IsRegistered(); registered {
		log.Printf("cliente ya registrado con el POS")
	} else {
		ctx, cancel := context.WithTimeout(context.Background(), 60*time.Second)
		defer cancel()
		log.Printf("cliente NO registrado, ejecutando vinculacion automatica...")
		if res, err := h.flow.Run(ctx); err != nil {
			log.Printf("WARN: vinculacion fallo (se reintentara al proximo arranque): %v", err)
		} else {
			log.Printf("vinculado: dispositivo=%d, impresoras=%d",
				res.Dispositivo.IDDispositivo, len(res.Impresoras))
		}
	}

	h.queue = registration.NewQueueWorker(db, h.apiClient, rules)
	h.queue.RunLoop(context.Background())

	h.srv = web.NewServer(db, rules, h.flow, h.apiClient, *port)
	go func() {
		if err := h.srv.Start(); err != nil {
			log.Printf("Error en servidor web: %v", err)
		}
	}()

	go h.cleanupLoop(context.Background())

	return nil
}

func (h *serviceHandler) shutdown() {
	if h.srv != nil {
		_ = h.srv.Stop()
	}
	if h.mon != nil {
		h.mon.Stop()
	}
	if h.db != nil {
		_ = h.db.Close()
	}
	log.Println("Componentes detenidos.")
}

func (h *serviceHandler) cleanupLoop(ctx context.Context) {
	t := time.NewTicker(24 * time.Hour)
	defer t.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case <-t.C:
			_ = h.db.CleanOldJobs(time.Now().AddDate(0, 0, -30))
		}
	}
}

func runService(dbFile, rulesFile string) {
	handler := &serviceHandler{dbFile: dbFile, rulesFile: rulesFile}
	if err := svc.Run(serviceName, handler); err != nil {
		log.Fatalf("Error en servicio (svc.Run): %v", err)
	}
}

// ===== Modo directo (consola) =====

func runDirect(dbFile, rulesFile string) {
	var db *database.DB
	var mon *spooler.SpoolerMonitor
	var srv *web.Server
	var apiClient *api.Client
	var rules *pricing.PricingRules
	var flow *registration.Flow
	var queue *registration.QueueWorker

	if err := startDirect(dbFile, rulesFile, &db, &mon, &srv, &apiClient, &rules, &flow, &queue); err != nil {
		log.Fatalf("Error: %v", err)
	}

	ch := make(chan os.Signal, 1)
	signal.Notify(ch, syscall.SIGINT, syscall.SIGTERM)
	<-ch
	log.Println("Senal recibida, cerrando...")
	stopDirect(mon, srv, db)
}

func startDirect(dbFile, rulesFile string,
	dbOut **database.DB, monOut **spooler.SpoolerMonitor, srvOut **web.Server,
	apiOut **api.Client, rulesOut **pricing.PricingRules,
	flowOut **registration.Flow, queueOut **registration.QueueWorker) error {

	log.Printf("Abriendo base de datos: %s", dbFile)
	db, err := database.New(dbFile)
	if err != nil {
		return fmt.Errorf("base de datos: %w", err)
	}
	*dbOut = db

	rules := pricing.LoadRulesOrDefault(rulesFile)
	*rulesOut = rules

	monitor := spooler.NewMonitor(db)
	if err := monitor.Start(); err != nil {
		db.Close()
		return fmt.Errorf("monitor: %w", err)
	}
	*monOut = monitor

	apiClient := newAPIClient(*apiURL, *apiToken)
	*apiOut = apiClient

	flow := &registration.Flow{
		DB: db, API: apiClient, BaseURL: *apiURL, AppVersion: appVersion,
	}
	*flowOut = flow

	// En modo directo NO se vincula automaticamente; el dashboard
	// tiene un boton "Vincular este equipo" (POST /api/bind/register).
	// Si ya hay identidad guardada, la reutilizamos silenciosamente.
	if registered, _ := flow.IsRegistered(); registered {
		log.Printf("cliente registrado con POS (id=%d). Reutilizando token.", lookupRemoteID(db))
	} else {
		log.Printf("cliente NO registrado. Abra http://localhost:%d y presione 'Vincular este equipo'.", *port)
	}

	queue := registration.NewQueueWorker(db, apiClient, rules)
	queue.RunLoop(context.Background())

	srv := web.NewServer(db, rules, flow, apiClient, *port)
	*srvOut = srv
	*queueOut = queue

	go func() {
		log.Printf("Iniciando servidor web en puerto %d...", *port)
		if err := srv.Start(); err != nil {
			log.Printf("Error en servidor web: %v", err)
		}
	}()

	go func() {
		t := time.NewTicker(24 * time.Hour)
		defer t.Stop()
		for range t.C {
			_ = db.CleanOldJobs(time.Now().AddDate(0, 0, -30))
		}
	}()

	return nil
}

func stopDirect(mon *spooler.SpoolerMonitor, srv *web.Server, db *database.DB) {
	if mon != nil {
		mon.Stop()
	}
	if srv != nil {
		_ = srv.Stop()
	}
	if db != nil {
		_ = db.Close()
	}
}

func lookupRemoteID(db *database.DB) int {
	if c, ok, err := db.GetClientIdentity(); err == nil && ok {
		return c.RemoteID
	}
	return 0
}

// newAPIClient crea el cliente API respetando el flag -api-insecure.
// Cuando el flag esta activo, usa NewClientInsecure y loguea la
// advertencia una sola vez.
func newAPIClient(baseURL, token string) *api.Client {
	if *apiInsecure {
		return api.NewClientInsecure(baseURL, token)
	}
	return api.NewClient(baseURL, token)
}

// jobStatusString mapea un bitmask Win32 a un string semantico.
// (Sigue siendo util para el log aunque el payload al POS cambio.)
func jobStatusString(status uint32) string {
	if status == 0 {
		return "pending"
	}
	if status&0x00000080 != 0 {
		return "printed"
	}
	if status&0x00000010 != 0 {
		return "printing"
	}
	if status&0x00000008 != 0 {
		return "spooling"
	}
	return "completed"
}
