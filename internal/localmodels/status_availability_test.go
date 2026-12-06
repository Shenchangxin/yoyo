package localmodels

import "testing"

// TestParseStatusAvailability 锁住 availability 的读法：可以下载时不带原因，原因码和显卡厂商只收白名单内的值。
func TestParseStatusAvailability(t *testing.T) {
	raw := []byte(`{
		"schema":"localmodels.library-status/v1",
		"tool_version":"0.1.0-dev.111",
		"host":{"platform":"windows","arch":"amd64","gpus":[]},
		"models":[
			{"id":"a:Q4","name":"A","state":"absent","availability":{"downloadable":false,"reason":{"code":"GPU_UNSUPPORTED","gpu_vendor":"intel"}}},
			{"id":"b:Q4","name":"B","state":"absent","availability":{"downloadable":true,"reason":{"code":"GPU_UNSUPPORTED"}}},
			{"id":"c:Q4","name":"C","state":"absent","availability":{"downloadable":false,"reason":{"code":"DRIVER_UPDATE_REQUIRED","required_cuda":"13.0","detected_cuda":"12.8","driver_version":"580"}}},
			{"id":"d:Q4","name":"D","state":"absent","availability":{"downloadable":false,"reason":{"code":"FROM_THE_FUTURE","gpu_vendor":"matrox"}}},
			{"id":"e:Q4","name":"E","state":"absent","availability":{"downloadable":false,"reason":{"code":"RUNTIME_DEPENDENCY_MISSING","missing_libraries":["libgomp1","libgomp1",""]}}},
			{"id":"f:Q4","name":"F","state":"absent"}
		]
	}`)
	_, _, models, _, err := ParseStatus(raw)
	if err != nil {
		t.Fatal(err)
	}
	if len(models) != 6 {
		t.Fatalf("models %d", len(models))
	}
	if m := models[0]; m.Downloadable == nil || *m.Downloadable || m.Unavailable == nil || m.Unavailable.Code != "GPU_UNSUPPORTED" || m.Unavailable.GPUVendor != "intel" {
		t.Fatalf("gpu %+v %+v", m.Downloadable, m.Unavailable)
	}
	if m := models[1]; m.Downloadable == nil || !*m.Downloadable || m.Unavailable != nil {
		t.Fatalf("downloadable must drop the reason: %+v", m.Unavailable)
	}
	if u := models[2].Unavailable; u == nil || u.RequiredCUDA != "13.0" || u.DetectedCUDA != "12.8" || u.DriverVersion != "580" {
		t.Fatalf("driver %+v", u)
	}
	if u := models[3].Unavailable; u == nil || u.Code != "UNAVAILABLE" || u.GPUVendor != "" {
		t.Fatalf("unknown code %+v", u)
	}
	if u := models[4].Unavailable; u == nil || len(u.MissingLibraries) != 1 || u.MissingLibraries[0] != "libgomp1" {
		t.Fatalf("libraries %+v", u)
	}
	if m := models[5]; m.Downloadable != nil || m.Unavailable != nil {
		t.Fatalf("no availability field must stay empty: %+v", m)
	}
}
