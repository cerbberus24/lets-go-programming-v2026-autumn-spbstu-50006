package main

import (
	"context"
	"fmt"
	"os/signal"
	"syscall"

	"github.com/aliyildirim/task-5/pkg/conveyer"
	"github.com/aliyildirim/task-5/pkg/handlers"
)

const channelSize = 10

func main() {
	ctx, stop := signal.NotifyContext(context.Background(), syscall.SIGINT, syscall.SIGTERM)
	defer stop()

	pipe := conveyer.New(channelSize)

	pipe.RegisterDecorator(handlers.PrefixDecoratorFunc, "input", "decorated")
	pipe.RegisterSeparator(handlers.SeparatorFunc, "decorated", []string{"first", "second"})
	pipe.RegisterMultiplexer(handlers.MultiplexerFunc, []string{"first", "second"}, "output")

	runCtx, cancel := context.WithCancel(ctx)
	defer cancel()

	done := make(chan error, 1)

	go func() {
		done <- pipe.Run(runCtx)
	}()

	for _, line := range []string{"hello", "no multiplexer here", "world"} {
		if err := pipe.Send("input", line); err != nil {
			panic(err)
		}
	}

	for range 2 {
		value, err := pipe.Recv("output")
		if err != nil {
			panic(err)
		}

		fmt.Printf("%s\n", value)
	}

	cancel()

	if err := <-done; err != nil {
		panic(err)
	}
}
