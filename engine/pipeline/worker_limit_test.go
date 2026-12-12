package pipeline

import "testing"

func TestWorkerCeilingCapsTunedCount(t *testing.T) {
	t.Cleanup(func() { SetWorkerCeiling(0) })

	for _, ceiling := range []int{1, 3} {
		SetWorkerCeiling(ceiling)
		if got := tunedWorkerCount(4); got > ceiling {
			t.Fatalf("tunedWorkerCount(4) = %d with ceiling %d", got, ceiling)
		}
	}

	SetWorkerCeiling(0)
	if got := tunedWorkerCount(4); got < 4 {
		t.Fatalf("tunedWorkerCount(4) = %d without a ceiling", got)
	}
}
