package main

import (
	"encoding/json"
	"fmt"
	"html"
	"html/template"
	"log"
	"math/rand"
	"net/http"
	"os"
	"sync"
	"time"

	"github.com/go-chi/chi/v5"
	"github.com/go-chi/chi/v5/middleware"
)

// TriviaResponse from Open Trivia DB
type TriviaResponse struct {
	ResponseCode int        `json:"response_code"`
	Results      []Question `json:"results"`
}

// Question represents a trivia question
type Question struct {
	Category         string   `json:"category"`
	Type             string   `json:"type"`
	Difficulty       string   `json:"difficulty"`
	Question         string   `json:"question"`
	CorrectAnswer    string   `json:"correct_answer"`
	IncorrectAnswers []string `json:"incorrect_answers"`
}

// ClientQuestion sent to frontend
type ClientQuestion struct {
	ID            string   `json:"id"`
	Category      string   `json:"category"`
	Difficulty    string   `json:"difficulty"`
	Question      string   `json:"question"`
	Answers       []string `json:"answers"`
	CorrectIndex  int      `json:"correct_index"`
	TimeLimit     int      `json:"time_limit"`
	Timestamp     int64    `json:"timestamp"`
}

// Cache for questions
type QuestionCache struct {
	mu       sync.RWMutex
	current  *ClientQuestion
	updated  time.Time
}

var (
	cache      = &QuestionCache{}
	httpClient = &http.Client{Timeout: 10 * time.Second}
	categories = map[string]int{
		"any":          0,
		"general":      9,
		"books":        10,
		"film":         11,
		"music":        12,
		"videogames":   15,
		"science":      17,
		"computers":    18,
		"math":         19,
		"sports":       21,
		"geography":    22,
		"history":      23,
		"animals":      27,
	}
)

func decodeHTML(s string) string {
	return html.UnescapeString(s)
}

func fetchQuestion(category string) (*ClientQuestion, error) {
	url := "https://opentdb.com/api.php?amount=1&type=multiple"
	
	if catID, ok := categories[category]; ok && catID > 0 {
		url = fmt.Sprintf("%s&category=%d", url, catID)
	}
	
	resp, err := httpClient.Get(url)
	if err != nil {
		return nil, fmt.Errorf("fetch error: %w", err)
	}
	defer resp.Body.Close()
	
	var triviaResp TriviaResponse
	if err := json.NewDecoder(resp.Body).Decode(&triviaResp); err != nil {
		return nil, fmt.Errorf("decode error: %w", err)
	}
	
	if len(triviaResp.Results) == 0 {
		return nil, fmt.Errorf("no questions returned")
	}
	
	q := triviaResp.Results[0]
	
	// Prepare answers with shuffled order
	answers := make([]string, 0, 4)
	answers = append(answers, decodeHTML(q.CorrectAnswer))
	for _, a := range q.IncorrectAnswers {
		answers = append(answers, decodeHTML(a))
	}
	
	// Shuffle answers
	rand.Shuffle(len(answers), func(i, j int) {
		answers[i], answers[j] = answers[j], answers[i]
	})
	
	// Find correct answer index after shuffle
	correctIndex := 0
	correctAnswer := decodeHTML(q.CorrectAnswer)
	for i, a := range answers {
		if a == correctAnswer {
			correctIndex = i
			break
		}
	}
	
	return &ClientQuestion{
		ID:           fmt.Sprintf("q_%d", time.Now().UnixNano()),
		Category:     decodeHTML(q.Category),
		Difficulty:   q.Difficulty,
		Question:     decodeHTML(q.Question),
		Answers:      answers,
		CorrectIndex: correctIndex,
		TimeLimit:    10,
		Timestamp:    time.Now().Unix(),
	}, nil
}

func updateCache(category string) {
	q, err := fetchQuestion(category)
	if err != nil {
		log.Printf("❌ Error fetching question: %v", err)
		return
	}
	
	cache.mu.Lock()
	cache.current = q
	cache.updated = time.Now()
	cache.mu.Unlock()
	
	log.Printf("✅ New question: %s [%s]", truncate(q.Question, 50), q.Difficulty)
}

func truncate(s string, max int) string {
	if len(s) <= max {
		return s
	}
	return s[:max] + "..."
}

func getCurrentQuestion() *ClientQuestion {
	cache.mu.RLock()
	defer cache.mu.RUnlock()
	return cache.current
}

func main() {
	rand.Seed(time.Now().UnixNano())
	
	// Initial fetch
	updateCache("any")
	
	// Background updater
	go func() {
		ticker := time.NewTicker(15 * time.Second)
		for range ticker.C {
			updateCache("any")
		}
	}()
	
	r := chi.NewRouter()
	r.Use(middleware.Logger)
	r.Use(middleware.Recoverer)
	r.Use(middleware.Compress(5))
	
	r.Get("/", handleIndex)
	r.Get("/events", handleSSE)
	r.Get("/api/question", handleAPIQuestion)
	r.Get("/health", handleHealth)
	
	port := os.Getenv("PORT")
	if port == "" {
		port = "8080"
	}
	
	log.Printf("🧠 Trivia Pulse running on http://localhost:%s", port)
	log.Fatal(http.ListenAndServe(":"+port, r))
}

func handleHealth(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Content-Type", "application/json")
	json.NewEncoder(w).Encode(map[string]string{"status": "healthy"})
}

func handleIndex(w http.ResponseWriter, r *http.Request) {
	tmpl := template.Must(template.New("index").Parse(indexHTML))
	tmpl.Execute(w, nil)
}

func handleSSE(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Content-Type", "text/event-stream")
	w.Header().Set("Cache-Control", "no-cache")
	w.Header().Set("Connection", "keep-alive")
	w.Header().Set("Access-Control-Allow-Origin", "*")
	w.Header().Set("X-Accel-Buffering", "no")
	
	flusher, ok := w.(http.Flusher)
	if !ok {
		http.Error(w, "SSE not supported", http.StatusInternalServerError)
		return
	}
	
	// Send initial question
	sendQuestion(w, flusher)
	
	// Keep connection alive and send updates
	ticker := time.NewTicker(15 * time.Second)
	keepAlive := time.NewTicker(5 * time.Second)
	defer ticker.Stop()
	defer keepAlive.Stop()
	
	lastSent := time.Now()
	
	for {
		select {
		case <-r.Context().Done():
			log.Println("📴 Client disconnected")
			return
		case <-keepAlive.C:
			fmt.Fprintf(w, ": keepalive\n\n")
			flusher.Flush()
		case <-ticker.C:
			cache.mu.RLock()
			updated := cache.updated
			cache.mu.RUnlock()
			
			if updated.After(lastSent) {
				sendQuestion(w, flusher)
				lastSent = time.Now()
			}
		}
	}
}

func sendQuestion(w http.ResponseWriter, flusher http.Flusher) {
	q := getCurrentQuestion()
	if q == nil {
		return
	}
	
	data, err := json.Marshal(q)
	if err != nil {
		log.Printf("❌ Marshal error: %v", err)
		return
	}
	
	fmt.Fprintf(w, "event: question\ndata: %s\n\n", data)
	flusher.Flush()
}

func handleAPIQuestion(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Content-Type", "application/json")
	
	q := getCurrentQuestion()
	if q == nil {
		http.Error(w, `{"error":"no question available"}`, http.StatusServiceUnavailable)
		return
	}
	
	json.NewEncoder(w).Encode(q)
}

var indexHTML = `<!DOCTYPE html>
<html lang="en">
<head>
    <meta charset="UTF-8">
    <meta name="viewport" content="width=device-width, initial-scale=1.0">
    <title>🧠 Trivia Pulse</title>
    <script src="https://cdn.tailwindcss.com"></script>
    <style>
        @keyframes pulse-glow {
            0%, 100% { box-shadow: 0 0 20px rgba(139, 92, 246, 0.3); }
            50% { box-shadow: 0 0 40px rgba(139, 92, 246, 0.6); }
        }
        @keyframes countdown {
            from { width: 100%; }
            to { width: 0%; }
        }
        .pulse-glow { animation: pulse-glow 2s ease-in-out infinite; }
        .countdown-bar { animation: countdown linear forwards; }
        .fade-in { animation: fadeIn 0.5s ease-out; }
        @keyframes fadeIn {
            from { opacity: 0; transform: translateY(10px); }
            to { opacity: 1; transform: translateY(0); }
        }
        @keyframes shake {
            0%, 100% { transform: translateX(0); }
            25% { transform: translateX(-5px); }
            75% { transform: translateX(5px); }
        }
        .shake { animation: shake 0.3s ease-in-out; }
        @keyframes celebrate {
            0% { transform: scale(1); }
            50% { transform: scale(1.05); }
            100% { transform: scale(1); }
        }
        .celebrate { animation: celebrate 0.3s ease-in-out; }
    </style>
</head>
<body class="min-h-screen bg-gradient-to-br from-gray-900 via-purple-900 to-gray-900">
    <!-- Header -->
    <header class="border-b border-purple-500/30 bg-black/30 backdrop-blur-sm">
        <div class="max-w-4xl mx-auto px-4 py-4">
            <div class="flex items-center justify-between">
                <div class="flex items-center gap-3">
                    <div class="w-10 h-10 rounded-xl bg-gradient-to-r from-purple-500 to-pink-500 flex items-center justify-center pulse-glow">
                        <span class="text-xl">🧠</span>
                    </div>
                    <div>
                        <h1 class="text-xl font-bold text-white">Trivia Pulse</h1>
                        <p class="text-xs text-purple-300">Real-time Trivia Challenge</p>
                    </div>
                </div>
                <div class="flex items-center gap-4">
                    <div id="connection-status" class="flex items-center gap-2 px-3 py-1 rounded-full bg-gray-800/50">
                        <span class="w-2 h-2 rounded-full bg-yellow-400 animate-pulse"></span>
                        <span class="text-xs text-gray-300">Connecting...</span>
                    </div>
                    <div class="text-right">
                        <div class="text-2xl font-bold text-white" id="score">0</div>
                        <div class="text-xs text-purple-300">Score</div>
                    </div>
                </div>
            </div>
        </div>
    </header>

    <!-- Main Content -->
    <main class="max-w-4xl mx-auto px-4 py-8">
        <!-- Stats Bar -->
        <div class="grid grid-cols-3 gap-4 mb-8">
            <div class="bg-gray-800/50 backdrop-blur rounded-xl p-4 border border-purple-500/20">
                <div class="text-xs text-gray-400 uppercase">Questions</div>
                <div class="text-2xl font-bold text-white" id="total-questions">0</div>
            </div>
            <div class="bg-gray-800/50 backdrop-blur rounded-xl p-4 border border-green-500/20">
                <div class="text-xs text-gray-400 uppercase">Correct</div>
                <div class="text-2xl font-bold text-green-400" id="correct-count">0</div>
            </div>
            <div class="bg-gray-800/50 backdrop-blur rounded-xl p-4 border border-pink-500/20">
                <div class="text-xs text-gray-400 uppercase">Streak</div>
                <div class="text-2xl font-bold text-pink-400" id="streak">0</div>
            </div>
        </div>

        <!-- Question Card -->
        <div id="question-card" class="bg-gray-800/70 backdrop-blur-lg rounded-2xl border border-purple-500/30 overflow-hidden shadow-2xl">
            <!-- Timer Bar -->
            <div class="h-1 bg-gray-700">
                <div id="timer-bar" class="h-full bg-gradient-to-r from-green-400 via-yellow-400 to-red-500 w-full transition-all duration-100"></div>
            </div>
            
            <!-- Question Content -->
            <div class="p-6 md:p-8">
                <!-- Category & Difficulty -->
                <div class="flex items-center justify-between mb-6">
                    <span id="category" class="px-3 py-1 bg-purple-500/20 text-purple-300 rounded-full text-sm">
                        Loading...
                    </span>
                    <span id="difficulty" class="px-3 py-1 rounded-full text-sm">
                        -
                    </span>
                </div>

                <!-- Question -->
                <h2 id="question" class="text-xl md:text-2xl font-semibold text-white mb-8 leading-relaxed">
                    Waiting for question...
                </h2>

                <!-- Answers Grid -->
                <div id="answers" class="grid grid-cols-1 md:grid-cols-2 gap-4">
                    <!-- Answers will be inserted here -->
                </div>

                <!-- Feedback -->
                <div id="feedback" class="hidden mt-6 p-4 rounded-xl text-center">
                </div>

                <!-- Next Question Timer -->
                <div class="mt-6 text-center">
                    <span class="text-sm text-gray-400">Next question in: </span>
                    <span id="next-timer" class="text-purple-400 font-mono">--</span>
                </div>
            </div>
        </div>

        <!-- Info Cards -->
        <div class="grid grid-cols-1 md:grid-cols-2 gap-4 mt-8">
            <div class="bg-gray-800/30 backdrop-blur rounded-xl p-4 border border-gray-700/50">
                <h3 class="text-white font-medium mb-2">⚡ How to Play</h3>
                <p class="text-gray-400 text-sm">New questions appear every 15 seconds. Answer before the timer runs out to score points!</p>
            </div>
            <div class="bg-gray-800/30 backdrop-blur rounded-xl p-4 border border-gray-700/50">
                <h3 class="text-white font-medium mb-2">🏆 Scoring</h3>
                <p class="text-gray-400 text-sm">+10 points for correct answers. Build streaks for bonus points!</p>
            </div>
        </div>
    </main>

    <!-- Footer -->
    <footer class="border-t border-gray-800 mt-12">
        <div class="max-w-4xl mx-auto px-4 py-6 text-center">
            <p class="text-gray-500 text-sm">
                Powered by <a href="https://opentdb.com" target="_blank" class="text-purple-400 hover:underline">Open Trivia Database</a>
                • Built with Go + SSE
            </p>
        </div>
    </footer>

    <script>
        // State
        let score = 0;
        let totalQuestions = 0;
        let correctCount = 0;
        let streak = 0;
        let currentQuestion = null;
        let answered = false;
        let timerInterval = null;
        let nextQuestionInterval = null;
        let timeLeft = 10;

        // Elements
        const els = {
            score: document.getElementById('score'),
            totalQuestions: document.getElementById('total-questions'),
            correctCount: document.getElementById('correct-count'),
            streak: document.getElementById('streak'),
            question: document.getElementById('question'),
            category: document.getElementById('category'),
            difficulty: document.getElementById('difficulty'),
            answers: document.getElementById('answers'),
            timerBar: document.getElementById('timer-bar'),
            feedback: document.getElementById('feedback'),
            nextTimer: document.getElementById('next-timer'),
            status: document.getElementById('connection-status'),
            card: document.getElementById('question-card')
        };

        // Connect to SSE
        function connect() {
            const eventSource = new EventSource('/events');
            
            eventSource.onopen = () => {
                els.status.innerHTML = '<span class="w-2 h-2 rounded-full bg-green-400"></span><span class="text-xs text-gray-300">Live</span>';
            };
            
            eventSource.addEventListener('question', (e) => {
                const question = JSON.parse(e.data);
                displayQuestion(question);
            });
            
            eventSource.onerror = () => {
                els.status.innerHTML = '<span class="w-2 h-2 rounded-full bg-red-400 animate-pulse"></span><span class="text-xs text-gray-300">Reconnecting...</span>';
                eventSource.close();
                setTimeout(connect, 3000);
            };
        }

        function displayQuestion(q) {
            if (currentQuestion && currentQuestion.id === q.id) return;
            
            currentQuestion = q;
            answered = false;
            timeLeft = q.time_limit;
            totalQuestions++;
            
            // Update UI
            els.totalQuestions.textContent = totalQuestions;
            els.question.textContent = q.question;
            els.category.textContent = q.category;
            
            // Difficulty styling
            const diffColors = {
                'easy': 'bg-green-500/20 text-green-300',
                'medium': 'bg-yellow-500/20 text-yellow-300',
                'hard': 'bg-red-500/20 text-red-300'
            };
            els.difficulty.className = ` + "`" + `px-3 py-1 rounded-full text-sm ${diffColors[q.difficulty] || 'bg-gray-500/20 text-gray-300'}` + "`" + `;
            els.difficulty.textContent = q.difficulty.toUpperCase();
            
            // Generate answer buttons
            els.answers.innerHTML = q.answers.map((answer, idx) => ` + "`" + `
                <button onclick="selectAnswer(${idx})" 
                    class="answer-btn p-4 rounded-xl border-2 border-gray-600 bg-gray-700/50 hover:bg-gray-600/50 hover:border-purple-500 text-white text-left transition-all duration-200 active:scale-95"
                    data-index="${idx}">
                    <span class="inline-flex items-center justify-center w-8 h-8 rounded-full bg-purple-500/30 text-purple-300 mr-3 text-sm font-bold">
                        ${String.fromCharCode(65 + idx)}
                    </span>
                    ${answer}
                </button>
            ` + "`" + `).join('');
            
            // Hide feedback
            els.feedback.classList.add('hidden');
            
            // Reset and start timer
            clearInterval(timerInterval);
            els.timerBar.style.width = '100%';
            els.timerBar.className = 'h-full bg-gradient-to-r from-green-400 via-yellow-400 to-red-500 transition-all duration-100';
            
            startTimer();
            startNextQuestionTimer();
            
            // Animation
            els.card.classList.remove('fade-in');
            void els.card.offsetWidth;
            els.card.classList.add('fade-in');
        }

        function startTimer() {
            const startTime = Date.now();
            const duration = timeLeft * 1000;
            
            timerInterval = setInterval(() => {
                if (answered) {
                    clearInterval(timerInterval);
                    return;
                }
                
                const elapsed = Date.now() - startTime;
                const remaining = Math.max(0, duration - elapsed);
                const percent = (remaining / duration) * 100;
                
                els.timerBar.style.width = percent + '%';
                
                if (remaining <= 0) {
                    clearInterval(timerInterval);
                    timeUp();
                }
            }, 50);
        }

        function startNextQuestionTimer() {
            clearInterval(nextQuestionInterval);
            let seconds = 15;
            els.nextTimer.textContent = seconds + 's';
            
            nextQuestionInterval = setInterval(() => {
                seconds--;
                els.nextTimer.textContent = seconds + 's';
                if (seconds <= 0) {
                    clearInterval(nextQuestionInterval);
                }
            }, 1000);
        }

        function selectAnswer(idx) {
            if (answered || !currentQuestion) return;
            answered = true;
            clearInterval(timerInterval);
            
            const buttons = document.querySelectorAll('.answer-btn');
            const correct = currentQuestion.correct_index === idx;
            
            buttons.forEach((btn, i) => {
                btn.disabled = true;
                btn.classList.remove('hover:bg-gray-600/50', 'hover:border-purple-500');
                
                if (i === currentQuestion.correct_index) {
                    btn.classList.add('border-green-500', 'bg-green-500/20');
                } else if (i === idx && !correct) {
                    btn.classList.add('border-red-500', 'bg-red-500/20', 'shake');
                }
            });
            
            if (correct) {
                streak++;
                correctCount++;
                const bonus = streak > 1 ? streak * 2 : 0;
                score += 10 + bonus;
                
                els.feedback.className = 'mt-6 p-4 rounded-xl text-center bg-green-500/20 border border-green-500/50';
                els.feedback.innerHTML = ` + "`" + `
                    <span class="text-green-400 text-lg font-bold">🎉 Correct!</span>
                    ${bonus > 0 ? '<span class="text-yellow-400 ml-2">+' + bonus + ' streak bonus!</span>' : ''}
                ` + "`" + `;
                els.card.classList.add('celebrate');
                setTimeout(() => els.card.classList.remove('celebrate'), 300);
            } else {
                streak = 0;
                els.feedback.className = 'mt-6 p-4 rounded-xl text-center bg-red-500/20 border border-red-500/50';
                els.feedback.innerHTML = '<span class="text-red-400 text-lg font-bold">❌ Wrong!</span>';
            }
            
            els.feedback.classList.remove('hidden');
            updateStats();
        }

        function timeUp() {
            if (answered) return;
            answered = true;
            streak = 0;
            
            const buttons = document.querySelectorAll('.answer-btn');
            buttons.forEach((btn, i) => {
                btn.disabled = true;
                if (i === currentQuestion.correct_index) {
                    btn.classList.add('border-green-500', 'bg-green-500/20');
                }
            });
            
            els.feedback.className = 'mt-6 p-4 rounded-xl text-center bg-yellow-500/20 border border-yellow-500/50';
            els.feedback.innerHTML = '<span class="text-yellow-400 text-lg font-bold">⏰ Time\'s up!</span>';
            els.feedback.classList.remove('hidden');
            
            updateStats();
        }

        function updateStats() {
            els.score.textContent = score;
            els.correctCount.textContent = correctCount;
            els.streak.textContent = streak;
        }

        // Start
        connect();
    </script>
</body>
</html>`
