package main

import (
	"bufio"
	"context"
	_ "embed"
	"encoding/json"
	"fmt"
	"log"
	"os"
	"strconv"
	"strings"
	"syscall"
	"time"

	"github.com/jackc/pgx/v5/pgxpool"
	"golang.org/x/term"
)

//go:embed config.json
var configData []byte

type Config struct {
	Host    string `json:"host"`
	Port    int    `json:"port"`
	DBName  string `json:"dbname"`
	SSLMode string `json:"sslmode"`
}

var pool *pgxpool.Pool
var ctx = context.Background()

// Белый список таблиц/колонок — имена из ввода допускаются в SQL только после проверки
var allowed = map[string]map[string]bool{
	"customers":   {"id": true, "full_name": true, "email": true, "created_at": true},
	"products":    {"id": true, "title": true, "price": true},
	"orders":      {"id": true, "customer_id": true, "order_date": true, "status": true},
	"order_items": {"id": true, "order_id": true, "product_id": true, "quantity": true, "unit_price": true},
}

var autoCols = map[string]bool{"id": true, "created_at": true, "order_date": true}

func main() {
	cfg, err := loadConfig()
	if err != nil {
		log.Fatalf("config: %v", err)
	}

	userLogin, userPassword, err := promptCredentials()
	if err != nil {
		log.Fatalf("creds: %v", err)
	}

	conn, cancel := context.WithTimeout(context.Background(), 15*time.Second)
	defer cancel()

	poolConfig, err := pgxpool.ParseConfig("")
	if err != nil {
		log.Fatalf("parse pool config: %v", err)
	}

	poolConfig.ConnConfig.Host = cfg.Host
	poolConfig.ConnConfig.Port = uint16(cfg.Port)
	poolConfig.ConnConfig.User = userLogin
	poolConfig.ConnConfig.Password = userPassword
	poolConfig.ConnConfig.Database = cfg.DBName
	poolConfig.ConnConfig.ConnectTimeout = 5 * time.Second
	poolConfig.MaxConns = 4

	pool, err = pgxpool.NewWithConfig(conn, poolConfig)
	if err != nil {
		log.Fatalf("create pool: %v", err)
	}
	defer pool.Close()

	if err := pool.Ping(conn); err != nil {
		log.Fatalf("ping: %v", err)
	}
	log.Printf("Successful connection to %s:%d/%s as %s", cfg.Host, cfg.Port, cfg.DBName, userLogin)

	var version string
	if err := pool.QueryRow(conn, "SELECT VERSION();").Scan(&version); err != nil {
		log.Fatalf("query: %v", err)
	}
	log.Printf("Postgres Version %s", version)

	// ===== МЕНЮ ЗАДАНИЯ №3 =====
	runMenu()
}

func loadConfig() (*Config, error) {
	var cfg Config
	if err := json.Unmarshal(configData, &cfg); err != nil {
		return nil, fmt.Errorf("parse json: %w", err)
	}
	if cfg.Port == 0 {
		cfg.Port = 5432
	}
	if cfg.SSLMode == "" {
		cfg.SSLMode = "disable"
	}
	if cfg.Host == "" || cfg.DBName == "" {
		return nil, fmt.Errorf("host and dbname is nessesary")
	}
	return &cfg, nil
}

func promptCredentials() (string, string, error) {
	reader := bufio.NewReader(os.Stdin)

	fmt.Print("Enter Login: ")
	userLogin, err := reader.ReadString('\n')
	if err != nil {
		return "", "", err
	}
	userLogin = strings.TrimSpace(userLogin)

	fmt.Print("Enter Password: ")
	bytePwd, err := term.ReadPassword(int(syscall.Stdin))
	fmt.Println()
	if err != nil {
		return "", "", err
	}

	if userLogin == "" || len(bytePwd) == 0 {
		return "", "", fmt.Errorf("Login or Password is empty")
	}
	return userLogin, string(bytePwd), nil
}

// ======================= МЕНЮ И CRUD =======================

func runMenu() {
	reader := bufio.NewReader(os.Stdin)
	for {
		fmt.Println(`
=== Меню ===
 1  Просмотр таблицы (без фильтра)
 2  Просмотр с фильтром по одному значению
 3  Просмотр с фильтром по двум значениям
 4  Обновить одну запись (кроме id)
 5  Обновить несколько записей общим значением (IN)
 6  Вставить одну строку в таблицу
 7  Вставить строку в 2 связанные таблицы (orders + order_items)
 8  Вставить несколько строк в одну таблицу
 0  Выход`)
		fmt.Print("Выбор: ")
		choice, _ := reader.ReadString('\n')
		choice = strings.TrimSpace(choice)

		switch choice {
		case "1":
			viewTable(reader)
		case "2":
			viewFiltered(reader)
		case "3":
			viewFilteredTwo(reader)
		case "4":
			updateSingle(reader)
		case "5":
			updateMany(reader)
		case "6":
			insertSingle(reader)
		case "7":
			insertRelated(reader)
		case "8":
			insertMany(reader)
		case "0":
			return
		default:
			fmt.Println("Неверный выбор")
		}
	}
}

func ask(r *bufio.Reader, prompt string) string {
	fmt.Print(prompt)
	s, _ := r.ReadString('\n')
	return strings.TrimSpace(s)
}

func validTable(t string) bool  { _, ok := allowed[t]; return ok }
func validCol(t, c string) bool { return allowed[t] != nil && allowed[t][c] }

func queryRows(sql string, args ...any) {
	qctx, cancel := context.WithTimeout(ctx, 10*time.Second)
	defer cancel()
	rows, err := pool.Query(qctx, sql, args...)
	if err != nil {
		fmt.Fprintln(os.Stderr, "Ошибка выполнения запроса.")
		log.Printf("query error: %v", err)
		return
	}
	defer rows.Close()
	fields := rows.FieldDescriptions()
	for _, f := range fields {
		fmt.Printf("%s\t", f.Name)
	}
	fmt.Println()
	n := 0
	for rows.Next() {
		vals, err := rows.Values()
		if err != nil {
			continue
		}
		for _, v := range vals {
			fmt.Printf("%v\t", v)
		}
		fmt.Println()
		n++
	}
	fmt.Printf("(%d строк)\n", n)
}

func execStmt(sql string, args ...any) bool {
	qctx, cancel := context.WithTimeout(ctx, 10*time.Second)
	defer cancel()
	ct, err := pool.Exec(qctx, sql, args...)
	if err != nil {
		fmt.Fprintln(os.Stderr, "Ошибка выполнения изменения.")
		log.Printf("exec error: %v", err)
		return false
	}
	fmt.Printf("Затронуто строк: %d\n", ct.RowsAffected())
	return true
}

// 1. SELECT * FROM table
func viewTable(r *bufio.Reader) {
	t := ask(r, "Таблица (customers/products/orders/order_items): ")
	if !validTable(t) {
		fmt.Println("Неизвестная таблица")
		return
	}
	queryRows(fmt.Sprintf("SELECT * FROM %s", t))
}

// 2. SELECT * FROM table WHERE col = $1
func viewFiltered(r *bufio.Reader) {
	t := ask(r, "Таблица: ")
	if !validTable(t) {
		fmt.Println("Неизвестная таблица")
		return
	}
	c := ask(r, "Колонка: ")
	if !validCol(t, c) {
		fmt.Println("Недопустимая колонка")
		return
	}
	v := ask(r, "Значение: ")
	queryRows(fmt.Sprintf("SELECT * FROM %s WHERE %s = $1", t, c), v)
}

// 3. SELECT * FROM table WHERE c1=$1 AND c2=$2
func viewFilteredTwo(r *bufio.Reader) {
	t := ask(r, "Таблица: ")
	if !validTable(t) {
		fmt.Println("Неизвестная таблица")
		return
	}
	c1 := ask(r, "Колонка 1: ")
	c2 := ask(r, "Колонка 2: ")
	if !validCol(t, c1) || !validCol(t, c2) {
		fmt.Println("Недопустимая колонка")
		return
	}
	v1 := ask(r, "Значение 1: ")
	v2 := ask(r, "Значение 2: ")
	queryRows(fmt.Sprintf("SELECT * FROM %s WHERE %s = $1 AND %s = $2", t, c1, c2), v1, v2)
}

// 4. UPDATE SET col=$1 WHERE id=$2
func updateSingle(r *bufio.Reader) {
	t := ask(r, "Таблица: ")
	if !validTable(t) {
		fmt.Println("Неизвестная таблица")
		return
	}
	c := ask(r, "Колонка для обновления: ")
	if !validCol(t, c) || autoCols[c] {
		fmt.Println("Недопустимая колонка (id/авто-поля менять нельзя)")
		return
	}
	v := ask(r, "Новое значение: ")
	idStr := ask(r, "ID записи: ")
	id, err := strconv.Atoi(idStr)
	if err != nil {
		fmt.Println("Некорректный ID")
		return
	}
	execStmt(fmt.Sprintf("UPDATE %s SET %s = $1 WHERE id = $2", t, c), v, id)
}

// 5. UPDATE SET col=$1 WHERE filter IN ($2,...)
func updateMany(r *bufio.Reader) {
	t := ask(r, "Таблица: ")
	if !validTable(t) {
		fmt.Println("Неизвестная таблица")
		return
	}
	c := ask(r, "Колонка для обновления: ")
	if !validCol(t, c) || autoCols[c] {
		fmt.Println("Недопустимая колонка")
		return
	}
	v := ask(r, "Новое значение: ")
	fc := ask(r, "Колонка для IN-фильтра: ")
	if !validCol(t, fc) {
		fmt.Println("Недопустимая колонка фильтра")
		return
	}
	raw := ask(r, "Значения через запятую: ")
	parts := strings.Split(raw, ",")
	ph := make([]string, len(parts))
	args := []any{v}
	for i, p := range parts {
		ph[i] = fmt.Sprintf("$%d", i+2)
		args = append(args, strings.TrimSpace(p))
	}
	execStmt(fmt.Sprintf("UPDATE %s SET %s = $1 WHERE %s IN (%s)",
		t, c, fc, strings.Join(ph, ",")), args...)
}

// 6. INSERT INTO table (cols) VALUES (...)
func insertSingle(r *bufio.Reader) {
	t := ask(r, "Таблица: ")
	if !validTable(t) {
		fmt.Println("Неизвестная таблица")
		return
	}
	var cols []string
	var args []any
	for col := range allowed[t] {
		if autoCols[col] {
			continue
		}
		v := ask(r, fmt.Sprintf("  %s (пусто = пропустить): ", col))
		if v != "" {
			cols = append(cols, col)
			args = append(args, v)
		}
	}
	if len(cols) == 0 {
		fmt.Println("Нет данных для вставки")
		return
	}
	ph := make([]string, len(cols))
	for i := range cols {
		ph[i] = fmt.Sprintf("$%d", i+1)
	}
	execStmt(fmt.Sprintf("INSERT INTO %s (%s) VALUES (%s)",
		t, strings.Join(cols, ","), strings.Join(ph, ",")), args...)
}

// 7. INSERT в orders + order_items (транзакция + RETURNING id)
func insertRelated(r *bufio.Reader) {
	custID, err := strconv.Atoi(ask(r, "ID покупателя: "))
	if err != nil {
		fmt.Println("Некорректный customer_id")
		return
	}
	status := ask(r, "Статус заказа: ")
	prodID, err := strconv.Atoi(ask(r, "ID товара: "))
	if err != nil {
		fmt.Println("Некорректный product_id")
		return
	}
	qty, err := strconv.Atoi(ask(r, "Количество: "))
	if err != nil {
		fmt.Println("Некорректное количество")
		return
	}
	price, err := strconv.ParseFloat(ask(r, "Цена за единицу: "), 64)
	if err != nil {
		fmt.Println("Некорректная цена")
		return
	}

	tctx, cancel := context.WithTimeout(ctx, 15*time.Second)
	defer cancel()
	tx, err := pool.Begin(tctx)
	if err != nil {
		fmt.Fprintln(os.Stderr, "Не удалось начать транзакцию.")
		log.Printf("begin: %v", err)
		return
	}
	defer tx.Rollback(tctx)

	var orderID int
	if err := tx.QueryRow(tctx,
		"INSERT INTO orders (customer_id, status) VALUES ($1,$2) RETURNING id",
		custID, status).Scan(&orderID); err != nil {
		fmt.Fprintln(os.Stderr, "Не удалось создать заказ.")
		log.Printf("order insert: %v", err)
		return
	}
	if _, err := tx.Exec(tctx,
		"INSERT INTO order_items (order_id, product_id, quantity, unit_price) VALUES ($1,$2,$3,$4)",
		orderID, prodID, qty, price); err != nil {
		fmt.Fprintln(os.Stderr, "Не удалось добавить позицию.")
		log.Printf("item insert: %v", err)
		return
	}
	if err := tx.Commit(tctx); err != nil {
		fmt.Fprintln(os.Stderr, "Не удалось зафиксировать транзакцию.")
		log.Printf("commit: %v", err)
		return
	}
	fmt.Printf("Готово: заказ #%d + позиция добавлены\n", orderID)
}

// 8. INSERT нескольких строк в одну таблицу
func insertMany(r *bufio.Reader) {
	t := ask(r, "Таблица: ")
	if !validTable(t) {
		fmt.Println("Неизвестная таблица")
		return
	}
	var cols []string
	for col := range allowed[t] {
		if autoCols[col] {
			continue
		}
		cols = append(cols, col)
	}
	fmt.Printf("Колонки в порядке ввода: %s\n", strings.Join(cols, ", "))

	var rows [][]any
	for {
		line := ask(r, "Строка значений через запятую (пусто = конец): ")
		if line == "" {
			break
		}
		parts := strings.Split(line, ",")
		if len(parts) != len(cols) {
			fmt.Printf("Ожидалось %d значений\n", len(cols))
			continue
		}
		row := make([]any, len(parts))
		for i := range parts {
			row[i] = strings.TrimSpace(parts[i])
		}
		rows = append(rows, row)
	}
	if len(rows) == 0 {
		fmt.Println("Нет данных")
		return
	}

	var groups []string
	var args []any
	idx := 1
	for _, row := range rows {
		ph := make([]string, len(cols))
		for i := range cols {
			ph[i] = fmt.Sprintf("$%d", idx)
			idx++
			args = append(args, row[i])
		}
		groups = append(groups, "("+strings.Join(ph, ",")+")")
	}
	execStmt(fmt.Sprintf("INSERT INTO %s (%s) VALUES %s",
		t, strings.Join(cols, ","), strings.Join(groups, ",")), args...)
}
