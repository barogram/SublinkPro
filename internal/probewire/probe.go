package probewire

type Job struct {
	ID        int
	Link      string
	Timeout   int
	Parallel  int
	Download  bool
	Alternate bool
	Providers []string
}
type Result struct {
	ID        int
	Status    string
	Alternate bool
	Code      int
	Delay     int64
	Bytes     int64
	Mbps      float64
	Services  map[string][2]string
}

type Batch struct {
	Ticket string
	Jobs   []Job
}
type Message struct {
	Busy     bool
	Platform string
	Ticket   string
	Results  []Result
}
