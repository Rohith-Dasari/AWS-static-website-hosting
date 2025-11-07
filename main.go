package main

import (
	"context"
	"errors"
	"fmt"
	"log"
	"os"
	"time"

	"github.com/aws/aws-sdk-go-v2/aws"
	"github.com/aws/aws-sdk-go-v2/config"
	cf "github.com/aws/aws-sdk-go-v2/service/cloudformation"
	cfTypes "github.com/aws/aws-sdk-go-v2/service/cloudformation/types"
	s3 "github.com/aws/aws-sdk-go-v2/service/s3"
)

func main() {
	ctx := context.Background()
	cfg, err := config.LoadDefaultConfig(ctx)
	if err != nil {
		log.Fatalf("unable to load SDK config, %v", err)
	}

	cfClient := cf.NewFromConfig(cfg)
	s3Client := s3.NewFromConfig(cfg)

	stackName := "cursor-run-03"
	templateFile := "template.yaml"

	bodyBytes, err := os.ReadFile(templateFile)
	if err != nil {
		log.Fatalf("failed to read template file: %v", err)
	}
	templateBody := string(bodyBytes)

	_, err = cfClient.CreateStack(ctx, &cf.CreateStackInput{
		StackName:    aws.String(stackName),
		TemplateBody: aws.String(templateBody),
		Capabilities: []cfTypes.Capability{cfTypes.CapabilityCapabilityNamedIam},
	})
	if err != nil {
		var alreadyExists *cfTypes.AlreadyExistsException
		if ok := (errors.As(err, &alreadyExists)); ok {
			fmt.Println("Stack already exists – updating instead")
			_, err2 := cfClient.UpdateStack(ctx, &cf.UpdateStackInput{
				StackName:    aws.String(stackName),
				TemplateBody: aws.String(templateBody),
				Capabilities: []cfTypes.Capability{cfTypes.CapabilityCapabilityNamedIam},
			})
			if err2 != nil {
				log.Fatalf("failed to update stack: %v", err2)
			}
		} else {
			log.Fatalf("failed to create stack: %v", err)
		}
	}

	waiter := cf.NewStackCreateCompleteWaiter(cfClient)
	err = waiter.Wait(ctx, &cf.DescribeStacksInput{
		StackName: aws.String(stackName),
	}, 10*time.Minute)
	if err != nil {
		log.Fatalf("error waiting for stack to complete: %v", err)
	}

	describe, err := cfClient.DescribeStacks(ctx, &cf.DescribeStacksInput{
		StackName: aws.String(stackName),
	})
	if err != nil || len(describe.Stacks) == 0 {
		log.Fatalf("unable to describe stack or find outputs: %v", err)
	}
	var bucketName string
	for _, out := range describe.Stacks[0].Outputs {
		if *out.OutputKey == "WebsiteBucketName" {
			bucketName = *out.OutputValue
		}
	}
	if bucketName == "" {
		log.Fatalf("could not find output for bucket name")
	}
	fmt.Println("Target bucket name:", bucketName)
	sourceBucket := "cursor-run"
	listResp, err := s3Client.ListObjectsV2(ctx, &s3.ListObjectsV2Input{
		Bucket: aws.String(sourceBucket),
	})
	if err != nil {
		log.Fatalf("error listing source bucket: %v", err)
	}

	for _, obj := range listResp.Contents {
		key := *obj.Key
		fmt.Printf("Copying object %s\n", key)
		_, err := s3Client.CopyObject(ctx, &s3.CopyObjectInput{
			Bucket:     aws.String(bucketName),
			CopySource: aws.String(fmt.Sprintf("%s/%s", sourceBucket, key)),
			Key:        aws.String(key),
		})
		if err != nil {
			log.Printf("error copying object %s: %v", key, err)
		}
	}

	fmt.Println("Done copying objects.")
}
