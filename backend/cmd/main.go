package main

//  now we need to capture the packets, from the websockets and then convert that into object and display that
// 1 websocket capture

import (
	"context"
	"fmt"
	"log"
	"net"
	"net/http"
	"os"
	"os/signal"
	"time"

	"ebpf-project/backend/broadcast"
	"ebpf-project/backend/collector"
	"ebpf-project/backend/database"
	"ebpf-project/backend/metrics"
	pb "ebpf-project/backend/pb"

	"google.golang.org/grpc"
)

func main() {
	if len(os.Args) < 2 {
		log.Fatalf("usage: %s <target-binary>", os.Args[0])
	}
	commit_hash := os.Args[1]

	PATH := "./data/app.db"
	connectionStructure := broadcast.New()
	databaseInstance, err := database.Open(PATH)
	if err != nil {
		log.Fatalf("Could not create an instance of the database %v", err)
	}
	handler := database.New(databaseInstance)

	http.HandleFunc("/ws", connectionStructure.HandleWS)
	http.HandleFunc("/history/{name}", handler.GetHistoryByName)

	fmt.Printf("Websocket server starting.. on 8080")
	sig := make(chan os.Signal, 2)
	signal.Notify(sig, os.Interrupt)
	go func() {
		if err := http.ListenAndServe(":8080", nil); err != nil {
			log.Printf("websocket server failed %v", err)
			sig <- os.Interrupt
		}
	}()

	// gRPC server that receives the events from the agent
	lis, err := net.Listen("tcp", ":50051")
	if err != nil {
		log.Fatalf("could not listen on :50051 %v", err)
	}
	grpcServer := grpc.NewServer()
	metricServer := metrics.NewMetricSystem(10 * time.Second)
	collectorServer := collector.NewServer(databaseInstance, connectionStructure, commit_hash, metricServer)
	pb.RegisterRoutingFunctionsServer(grpcServer, collectorServer)
	go func() {
		if err := grpcServer.Serve(lis); err != nil {
			log.Printf("collector has failed %v", err)
			sig <- os.Interrupt
		}
	}()

	// tick: every second Prune + Snapshot + broadcast (lives in collector, which owns the lock)
	ctx, cancel := context.WithCancel(context.Background())
	go collectorServer.Run(ctx)

	// wait for all the process to finish and then exit, most important ->  ws server.
	answer := <-sig
	cancel() // stop the tick
	handler.Close()
	log.Fatalf("There has been an error %v", answer)
	// wait for thread to finish and join or is it bad practice
}
