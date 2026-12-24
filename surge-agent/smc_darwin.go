//go:build darwin && cgo

package main

/*
#cgo LDFLAGS: -framework IOKit -framework CoreFoundation
#include <IOKit/IOKitLib.h>
#include <CoreFoundation/CoreFoundation.h>
#include <stdint.h>
#include <string.h>

typedef struct {
    uint8_t  major;
    uint8_t  minor;
    uint8_t  build;
    uint8_t  reserved;
    uint16_t release;
} SMCKeyData_vers_t;

typedef struct {
    uint16_t version;
    uint16_t length;
    uint32_t cpuPLimit;
    uint32_t gpuPLimit;
    uint32_t memPLimit;
} SMCKeyData_pLimitData_t;

typedef struct {
    uint32_t dataSize;
    uint32_t dataType;
    uint8_t  dataAttributes;
} SMCKeyData_keyInfo_t;

typedef struct {
    uint32_t                key;
    SMCKeyData_vers_t       vers;
    SMCKeyData_pLimitData_t pLimitData;
    SMCKeyData_keyInfo_t    keyInfo;
    uint8_t                 result;
    uint8_t                 status;
    uint8_t                 data8;
    uint32_t                data32;
    uint8_t                 bytes[32];
} SMCKeyData_t;

typedef struct {
    double tempC;
    double powerW;
    double fanRpm;
    double fanMinRpm;
    double fanMaxRpm;
    int    ok;
} SMCSample;

static uint32_t smc_fourcc(const char *s) {
    return ((uint32_t)(uint8_t)s[0] << 24) |
           ((uint32_t)(uint8_t)s[1] << 16) |
           ((uint32_t)(uint8_t)s[2] << 8)  |
           ((uint32_t)(uint8_t)s[3]);
}

static int smc_read_float(io_connect_t conn, const char *key, double *outVal) {
    SMCKeyData_t inp, out;
    memset(&inp, 0, sizeof(inp));
    memset(&out, 0, sizeof(out));
    inp.key = smc_fourcc(key);
    inp.data8 = 9; // SMC_CMD_READ_KEYINFO
    size_t outSize = sizeof(out);
    kern_return_t kr = IOConnectCallStructMethod(conn, 2, &inp, sizeof(inp), &out, &outSize);
    if (kr != KERN_SUCCESS || out.keyInfo.dataSize == 0) {
        return 0;
    }

    uint32_t dataType = out.keyInfo.dataType;
    uint32_t dataSize = out.keyInfo.dataSize;

    memset(&inp, 0, sizeof(inp));
    memset(&out, 0, sizeof(out));
    inp.key = smc_fourcc(key);
    inp.keyInfo.dataSize = dataSize;
    inp.data8 = 5; // SMC_CMD_READ_BYTES
    outSize = sizeof(out);
    kr = IOConnectCallStructMethod(conn, 2, &inp, sizeof(inp), &out, &outSize);
    if (kr != KERN_SUCCESS) {
        return 0;
    }

    if (dataType == smc_fourcc("flt ") && dataSize == 4) {
        float fv = 0;
        memcpy(&fv, out.bytes, 4);
        *outVal = (double)fv;
        return 1;
    }
    if (dataType == smc_fourcc("sp78") && dataSize == 2) {
        int16_t sv = (int16_t)(((uint16_t)out.bytes[0] << 8) | out.bytes[1]);
        *outVal = (double)sv / 256.0;
        return 1;
    }
    if (dataType == smc_fourcc("fpe2") && dataSize == 2) {
        uint16_t uv = ((uint16_t)out.bytes[0] << 8) | out.bytes[1];
        *outVal = (double)uv / 4.0;
        return 1;
    }
    return 0;
}

static SMCSample read_apple_smc(void) {
    SMCSample s;
    memset(&s, 0, sizeof(s));

    io_service_t svc = IOServiceGetMatchingService(kIOMainPortDefault, IOServiceMatching("AppleSMC"));
    if (svc == 0) {
        return s;
    }
    io_connect_t conn = 0;
    kern_return_t kr = IOServiceOpen(svc, mach_task_self(), 0, &conn);
    IOObjectRelease(svc);
    if (kr != KERN_SUCCESS || conn == 0) {
        return s;
    }

    // Apple Silicon CPU core temperature sensors
    const char *tempKeys[] = {"Tp01", "Tp05", "Tp09", "Te05", "Tp0D", "Tp0b", "Tp0f", "TC0P"};
    double tSum = 0;
    int tCnt = 0;
    for (int i = 0; i < (int)(sizeof(tempKeys)/sizeof(tempKeys[0])); i++) {
        double v = 0;
        if (smc_read_float(conn, tempKeys[i], &v) && v > 15.0 && v < 115.0) {
            tSum += v;
            tCnt++;
        }
    }
    if (tCnt > 0) {
        s.tempC = tSum / (double)tCnt;
        s.ok = 1;
    }

    // System total power (W)
    double pw = 0;
    if (smc_read_float(conn, "PSTR", &pw) && pw > 0.1 && pw < 400.0) {
        s.powerW = pw;
        s.ok = 1;
    } else if (smc_read_float(conn, "PDTR", &pw) && pw > 0.1 && pw < 400.0) {
        s.powerW = pw;
        s.ok = 1;
    }

    // Fan RPM
    double rpm = 0;
    if (smc_read_float(conn, "F0Ac", &rpm) && rpm >= 0 && rpm < 15000.0) {
        s.fanRpm = rpm;
        s.ok = 1;
    }
    double rmin = 0, rmax = 0;
    if (smc_read_float(conn, "F0Mn", &rmin) && rmin >= 0) {
        s.fanMinRpm = rmin;
    }
    if (smc_read_float(conn, "F0Mx", &rmax) && rmax > 0) {
        s.fanMaxRpm = rmax;
    }

    IOServiceClose(conn);
    return s;
}
*/
import "C"

type SMCSensors struct {
	Available bool
	TempC     float64
	PowerW    float64
	FanRpm    int
	FanMinRpm int
	FanMaxRpm int
}

func readMacSMCSensors() SMCSensors {
	raw := C.read_apple_smc()
	if raw.ok == 0 {
		return SMCSensors{}
	}
	return SMCSensors{
		Available: true,
		TempC:     roundTo(float64(raw.tempC), 1),
		PowerW:    roundTo(float64(raw.powerW), 2),
		FanRpm:    int(raw.fanRpm + 0.5),
		FanMinRpm: int(raw.fanMinRpm + 0.5),
		FanMaxRpm: int(raw.fanMaxRpm + 0.5),
	}
}
