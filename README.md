# 🧠 Trivia Pulse

![Go Version](https://img.shields.io/badge/Go-1.21+-00ADD8?style=for-the-badge&logo=go&logoColor=white)
![SSE](https://img.shields.io/badge/SSE-Real--time-FF6B6B?style=for-the-badge&logo=lightning&logoColor=white)
![Tailwind CSS](https://img.shields.io/badge/Tailwind-UI-38B2AC?style=for-the-badge&logo=tailwind-css&logoColor=white)
![Open Trivia DB](https://img.shields.io/badge/API-Open_Trivia_DB-9B59B6?style=for-the-badge)
![Render](https://img.shields.io/badge/Render-Deployed-46E3B7?style=for-the-badge&logo=render&logoColor=white)

Real-time trivia challenge with Server-Sent Events. New questions stream every 15 seconds - test your knowledge live!

## ✨ Features

- 🎯 **Live Trivia Stream** — New questions every 15 seconds via SSE
- 📚 **Multiple Categories** — Science, History, Sports, Entertainment & more
- 🎚️ **Difficulty Levels** — Easy, Medium, Hard
- ⏱️ **Answer Timer** — 10-second countdown before reveal
- 🏆 **Score Tracking** — Track your correct answers
- 📱 **Responsive Design** — Beautiful Tailwind CSS interface
- 🔌 **Zero Config** — No API keys required

## 🚀 Quick Start

Clone and run:

```bash
git clone https://github.com/smart-developer1791/go-trivia-pulse
cd go-trivia-pulse
```

Initialize and start:

```bash
go mod tidy
go run .
```

Open http://localhost:8080 🎮

## 📁 Project Structure

```text
go-trivia-pulse/
├── main.go          # Server, SSE, trivia logic
├── go.mod           # Go module
├── render.yaml      # Render deployment
├── .gitignore       # Git ignore rules
└── README.md        # Documentation
```

## 🔌 API Used

**Open Trivia Database** — Free trivia API with 4,000+ questions

- Endpoint: `https://opentdb.com/api.php`
- No authentication required
- Multiple categories and difficulties

## 🛠️ Tech Stack

| Component | Technology |
|-----------|------------|
| Backend | Go 1.21+ |
| Router | Chi v5 |
| Real-time | Server-Sent Events |
| Frontend | Tailwind CSS |
| API | Open Trivia DB |

## 🎮 How It Works

1. **Connect** — Browser establishes SSE connection
2. **Stream** — Server sends new trivia question every 15s
3. **Answer** — Click your answer before timer expires
4. **Score** — Track correct answers in real-time

## 📡 Endpoints

| Endpoint | Description |
|----------|-------------|
| `GET /` | Main trivia interface |
| `GET /events` | SSE trivia stream |
| `GET /api/question` | Single question JSON |

## 🌐 Environment

| Variable | Default | Description |
|----------|---------|-------------|
| `PORT` | 8080 | Server port |

---

## Deploy in 10 seconds

[![Deploy to Render](https://render.com/images/deploy-to-render-button.svg)](https://render.com/deploy)
