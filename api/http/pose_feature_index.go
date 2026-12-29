package httpapi

import (
	"encoding/json"
	"os"

	"upload/internal/posecache"
)

type poseFeatureIndex = posecache.Index

func poseFeatureIndexFor(f *os.File) (*poseFeatureIndex, error) {
	return posecache.IndexFor(f)
}

func poseFeatureData(clip string) (int, json.RawMessage, error) {
	return posecache.FeatureData(poseTrainRoot, clip)
}

func poseCountFeatures() int {
	count, _, _ := poseFeatureData("")
	return count
}
