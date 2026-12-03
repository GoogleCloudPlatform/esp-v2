// Copyright 2026 Google LLC
//
// Licensed under the Apache License, Version 2.0 (the "License");
// you may not use this file except in compliance with the License.
// You may obtain a copy of the License at
//
//      http://www.apache.org/licenses/LICENSE-2.0
//
// Unless required by applicable law or agreed to in writing, software
// distributed under the License is distributed on an "AS IS" BASIS,
// WITHOUT WARRANTIES OR CONDITIONS OF ANY KIND, either express or implied.
// See the License for the specific language governing permissions and
// limitations under the License.

package platform

import (
	"math"
	"testing"
)

func TestMaxTestNumPortRangeWithinBounds(t *testing.T) {
	maxPortsPerTest := uint32(portNum + jwtPortNum)
	highestInitialEnd := uint32(portBase) + uint32(maxTestNum)*maxPortsPerTest
	if highestInitialEnd > math.MaxUint16 {
		t.Errorf("initial port range ends at %d (maxTestNum=%d, maxPortsPerTest=%d), exceeds uint16 max %d",
			highestInitialEnd, maxTestNum, maxPortsPerTest, math.MaxUint16)
	}
	// Verify initial ranges do not collide with the 32024..32027 pre-allocated JWT ports.
	if highestInitialEnd >= 32024 {
		t.Errorf("initial port range ends at %d, overlaps pre-allocated port 32024", highestInitialEnd)
	}
}
