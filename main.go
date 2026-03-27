package main

import (
	"fmt"
	"log"
	"os"
	"strconv"
	"time"

	finnhub "github.com/Finnhub-Stock-API/finnhub-go/v2"
	ui "github.com/gizak/termui/v3"
	"github.com/gizak/termui/v3/widgets"
	"github.com/joho/godotenv"

	"termstockticker/circularbuffer"
	"termstockticker/stock"
)

const refreshInterval = 15 * time.Second

var (
	pHeader *widgets.Paragraph
	pStats  *widgets.Paragraph
	lcChart *widgets.Plot
	lRecent *widgets.List
	pStatus *widgets.Paragraph
	grid    *ui.Grid
)

func main() {
	loadEnvironmentVariables()
	apiKey     := getApiKey()
	symbol     := getStockSymbol()
	bufferSize := getBufferSize()

	buf := circularbuffer.CreateBuffer(bufferSize)

	if err := ui.Init(); err != nil {
		log.Fatalf("failed to initialize termui: %v", err)
	}
	defer ui.Close()

	initWidgets()
	buildGrid()

	var lastStockInfo finnhub.Quote
	var lastUpdated   time.Time
	countdown := int(refreshInterval.Seconds())

	// Render placeholder state while first fetch runs
	updateWidgets(lastStockInfo, symbol, buf, lastUpdated, countdown)
	renderAll()

	// Initial synchronous fetch before entering event loop
	info, err := stock.GetStockInfo(symbol, apiKey)
	if err == nil {
		lastStockInfo = info
		lastUpdated   = time.Now()
		buf.Add(float64(*info.C))
		updateWidgets(lastStockInfo, symbol, buf, lastUpdated, countdown)
		renderAll()
	}

	uiTicker := time.NewTicker(1 * time.Second)
	defer uiTicker.Stop()

	lastFetch := time.Now()
	if !lastUpdated.IsZero() {
		lastFetch = lastUpdated
	}

	uiEvents := ui.PollEvents()

	for {
		select {
		case e := <-uiEvents:
			switch {
			case e.Type == ui.KeyboardEvent && (e.ID == "q" || e.ID == "Q"):
				return
			case e.Type == ui.ResizeEvent:
				renderAll()
			}

		case <-uiTicker.C:
			elapsed   := time.Since(lastFetch)
			remaining := refreshInterval - elapsed
			if remaining < 0 {
				remaining = 0
			}
			countdown = int(remaining.Seconds())

			if elapsed >= refreshInterval {
				info, err := stock.GetStockInfo(symbol, apiKey)
				if err == nil {
					lastStockInfo = info
					lastUpdated   = time.Now()
					lastFetch     = time.Now()
					buf.Add(float64(*lastStockInfo.C))
				}
				countdown = int(refreshInterval.Seconds())
			}

			updateWidgets(lastStockInfo, symbol, buf, lastUpdated, countdown)
			renderAll()
		}
	}
}

func initWidgets() {
	// Header — full-width title bar
	pHeader = widgets.NewParagraph()
	pHeader.BorderStyle.Fg = ui.ColorCyan
	pHeader.WrapText = false

	// Stats panel — current price + OHLC breakdown
	pStats = widgets.NewParagraph()
	pStats.Title = " MARKET DATA "
	pStats.TitleStyle = ui.NewStyle(ui.ColorYellow, ui.ColorClear, ui.ModifierBold)
	pStats.BorderStyle.Fg = ui.ColorCyan
	pStats.WrapText = false

	// Price chart — smooth Braille line chart
	lcChart = widgets.NewPlot()
	lcChart.Title = " P R I C E   H I S T O R Y "
	lcChart.TitleStyle = ui.NewStyle(ui.ColorYellow, ui.ColorClear, ui.ModifierBold)
	lcChart.BorderStyle.Fg = ui.ColorCyan
	lcChart.Marker = widgets.MarkerBraille
	lcChart.LineColors[0] = ui.ColorGreen
	lcChart.AxesColor = ui.ColorWhite
	lcChart.DrawDirection = widgets.DrawLeft
	lcChart.Data = [][]float64{{0, 0}} // guard: braille renderer requires ≥ 2 points

	// Recent prices list
	lRecent = widgets.NewList()
	lRecent.Title = " RECENT PRICES "
	lRecent.TitleStyle = ui.NewStyle(ui.ColorYellow, ui.ColorClear, ui.ModifierBold)
	lRecent.BorderStyle.Fg = ui.ColorCyan
	lRecent.TextStyle = ui.NewStyle(ui.ColorWhite)

	// Status bar — update time, countdown, keybindings
	pStatus = widgets.NewParagraph()
	pStatus.BorderStyle.Fg = ui.ColorCyan
	pStatus.WrapText = false
}

func buildGrid() {
	grid = ui.NewGrid()
	grid.Set(
		ui.NewRow(0.15, pHeader),
		ui.NewRow(0.76,
			ui.NewCol(0.22, pStats),
			ui.NewCol(0.56, lcChart),
			ui.NewCol(0.22, lRecent),
		),
		ui.NewRow(0.09, pStatus),
	)
}

func renderAll() {
	w, h := ui.TerminalDimensions()
	if w < 40 || h < 10 {
		return
	}
	grid.SetRect(0, 0, w, h)
	ui.Render(grid)
}

func updateWidgets(
	info        finnhub.Quote,
	symbol      string,
	buf         *circularbuffer.CircularBuffer,
	lastUpdated time.Time,
	countdown   int,
) {
	pHeader.Text = buildHeaderText(symbol)
	pStats.Text  = buildStatsText(info)

	// Braille renderer requires ≥ 2 data points or it panics
	data := buf.GetAll()
	switch len(data) {
	case 0:
		data = []float64{0, 0}
	case 1:
		data = []float64{data[0], data[0]}
	}
	lcChart.Data = [][]float64{data}

	lRecent.Rows = buildRecentRows(buf)
	pStatus.Text = buildStatusText(lastUpdated, countdown)
}

func buildHeaderText(symbol string) string {
	left  := "[  ◈  STOCK TICKER TERMINAL](fg:cyan,mod:bold)"
	mid   := fmt.Sprintf("[  %s  ](fg:yellow,mod:bold)", symbol)
	right := "[● LIVE  ](fg:green,mod:bold)"
	return fmt.Sprintf("%s          %s          %s", left, mid, right)
}

func buildStatsText(info finnhub.Quote) string {
	if info.C == nil {
		return "\n\n  [Fetching market data...](fg:yellow)\n\n  [Please wait](fg:cyan)"
	}

	currentPrice := float64(*info.C)
	change       := float64(*info.D)
	changePct    := float64(*info.Dp)
	open         := float64(*info.O)
	high         := float64(*info.H)
	low          := float64(*info.L)
	prevClose    := float64(*info.Pc)

	dirColor := "green"
	arrow    := "▲"
	if change < 0 {
		dirColor = "red"
		arrow    = "▼"
	}

	return fmt.Sprintf(
		"\n  [CURRENT PRICE](fg:cyan,mod:bold)\n\n"+
			"  [$%.2f](fg:white,mod:bold)  [%s](fg:%s,mod:bold)\n"+
			"  [%+.2f  (%+.2f%%)](fg:%s)\n\n"+
			"  [────────────────](fg:cyan)\n\n"+
			"  [OPEN  ](fg:cyan)[$%.2f](fg:white)\n"+
			"  [HIGH  ](fg:green)[$%.2f](fg:white)\n"+
			"  [LOW   ](fg:red)[$%.2f](fg:white)\n"+
			"  [PREV  ](fg:yellow)[$%.2f](fg:white)",
		currentPrice, arrow, dirColor,
		change, changePct, dirColor,
		open, high, low, prevClose,
	)
}

func buildStatusText(lastUpdated time.Time, countdown int) string {
	var timeStr string
	if lastUpdated.IsZero() {
		timeStr = "--:--:-- --"
	} else {
		timeStr = lastUpdated.Format("3:04:05 PM")
	}

	countdownColor := "white"
	if countdown < 5 {
		countdownColor = "yellow"
	}

	return fmt.Sprintf(
		"  [Updated:](fg:cyan) [%s](fg:white)          "+
			"[Next refresh:](fg:cyan) [%02d:%02d](fg:%s)          "+
			"[[Q] Quit](fg:yellow)",
		timeStr,
		countdown/60, countdown%60,
		countdownColor,
	)
}

func buildRecentRows(buf *circularbuffer.CircularBuffer) []string {
	prices := buf.GetLastN(20)
	rows   := make([]string, len(prices))
	for i, p := range prices {
		rows[i] = fmt.Sprintf("  [$ %.2f](fg:white)", p)
	}
	return rows
}

func loadEnvironmentVariables() {
	if err := godotenv.Load(); err != nil {
		log.Fatal("Error loading .env file")
	}
}

func getApiKey() string {
	return os.Getenv("API_KEY")
}

func getStockSymbol() string {
	return os.Getenv("STOCK_SYMBOL")
}

func getBufferSize() int {
	bufferSizeStr := os.Getenv("BUFFER_SIZE")
	bufferSize, err := strconv.Atoi(bufferSizeStr)
	if err != nil {
		return 50
	}
	return bufferSize
}
