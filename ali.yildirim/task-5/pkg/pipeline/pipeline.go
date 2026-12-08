package pipeline

import (
	"context"
	"errors"
	"sync"
)

const undefinedValue = "undefined"

var (
	ErrChanNotFound    = errors.New("chan not found")
	ErrPipelineStopped = errors.New("pipeline stopped")
)

type decoratorFunc func(ctx context.Context, input chan string, output chan string) error
type multiplexerFunc func(ctx context.Context, inputs []chan string, output chan string) error
type separatorFunc func(ctx context.Context, input chan string, outputs []chan string) error

type Pipeline struct {
	size     int
	mutex    sync.RWMutex
	channels map[string]chan string
	tasks    []func(ctx context.Context) error
	done     chan struct{}
	doneOnce sync.Once
	closed   bool
}

func New(size int) *Pipeline {
	return &Pipeline{
		size:     size,
		mutex:    sync.RWMutex{},
		channels: make(map[string]chan string),
		tasks:    nil,
		done:     make(chan struct{}),
		doneOnce: sync.Once{},
		closed:   false,
	}
}

func (p *Pipeline) channel(name string) chan string {
	existing, found := p.channels[name]
	if found {
		return existing
	}

	created := make(chan string, p.size)
	p.channels[name] = created

	return created
}

func (p *Pipeline) RegisterDecorator(
	handler func(ctx context.Context, input chan string, output chan string) error,
	input string,
	output string,
) {
	p.mutex.Lock()
	defer p.mutex.Unlock()

	inputChan := p.channel(input)
	outputChan := p.channel(output)

	p.tasks = append(p.tasks, func(ctx context.Context) error {
		return decoratorFunc(handler)(ctx, inputChan, outputChan)
	})
}

func (p *Pipeline) RegisterMultiplexer(
	handler func(ctx context.Context, inputs []chan string, output chan string) error,
	inputs []string,
	output string,
) {
	p.mutex.Lock()
	defer p.mutex.Unlock()

	inputChans := make([]chan string, 0, len(inputs))
	for _, name := range inputs {
		inputChans = append(inputChans, p.channel(name))
	}

	outputChan := p.channel(output)

	p.tasks = append(p.tasks, func(ctx context.Context) error {
		return multiplexerFunc(handler)(ctx, inputChans, outputChan)
	})
}

func (p *Pipeline) RegisterSeparator(
	handler func(ctx context.Context, input chan string, outputs []chan string) error,
	input string,
	outputs []string,
) {
	p.mutex.Lock()
	defer p.mutex.Unlock()

	inputChan := p.channel(input)

	outputChans := make([]chan string, 0, len(outputs))
	for _, name := range outputs {
		outputChans = append(outputChans, p.channel(name))
	}

	p.tasks = append(p.tasks, func(ctx context.Context) error {
		return separatorFunc(handler)(ctx, inputChan, outputChans)
	})
}

func (p *Pipeline) Run(ctx context.Context) error {
	p.mutex.RLock()
	tasks := make([]func(ctx context.Context) error, len(p.tasks))
	copy(tasks, p.tasks)
	p.mutex.RUnlock()

	runCtx, cancel := context.WithCancel(ctx)
	defer cancel()

	var (
		waitGroup sync.WaitGroup
		errOnce   sync.Once
		firstErr  error
	)

	for _, task := range tasks {
		waitGroup.Add(1)

		go func(run func(ctx context.Context) error) {
			defer waitGroup.Done()

			if err := run(runCtx); err != nil {
				errOnce.Do(func() {
					firstErr = err
				})
				cancel()
			}
		}(task)
	}

	waitGroup.Wait()
	p.shutdown()

	return firstErr
}

func (p *Pipeline) shutdown() {
	p.doneOnce.Do(func() {
		close(p.done)
	})

	p.mutex.Lock()
	defer p.mutex.Unlock()

	if p.closed {
		return
	}

	p.closed = true

	for _, channel := range p.channels {
		close(channel)
	}
}

func (p *Pipeline) Send(input string, data string) error {
	p.mutex.RLock()
	defer p.mutex.RUnlock()

	channel, found := p.channels[input]
	if !found {
		return ErrChanNotFound
	}

	if p.closed {
		return ErrPipelineStopped
	}

	select {
	case channel <- data:
		return nil
	case <-p.done:
		return ErrPipelineStopped
	}
}

func (p *Pipeline) Recv(output string) (string, error) {
	p.mutex.RLock()
	channel, found := p.channels[output]
	p.mutex.RUnlock()

	if !found {
		return "", ErrChanNotFound
	}

	data, ok := <-channel
	if !ok {
		return undefinedValue, nil
	}

	return data, nil
}
