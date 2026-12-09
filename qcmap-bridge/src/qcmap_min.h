// qcmap_min.h -- minimal reconstructed header for QCMAP_Client.
//
// Signatures below were extracted from
//   nm -D /usr/lib/libqcmap_client.so.1.0.0 | c++filt
// Return types are not visible in the demangled output; QCMAP_Client
// methods almost universally return int (0 on success, nonzero
// QMI_ERR_*). The caller still consults the qmi_error_type_v01 out-param
// for meaningful error codes.
//
// The qcmap_msgr_* enums are 32-bit (standard IDL-generated); structs
// are left opaque here except where we need to touch their fields --
// then they're declared with the specific minimum layout we care about.
//
// This header is hand-rolled from binary RE; it carries NO Qualcomm
// source. Methods we don't call yet are omitted to keep the surface
// small.
#pragma once
#include <stdint.h>

// qmi_error_type_v01 is a named enum (not a typedef) in the Qualcomm
// QMI common header -- the mangled reference P18qmi_error_type_v01
// in the .so tells us it has distinct type identity, so we can't just
// typedef it to uint32_t. Forward-declare it with a sentinel value so
// g++ generates the same mangled argument.
enum qmi_error_type_v01 { QMI_ERR_PLACEHOLDER = 0 };

// WWAN status: also a named enum, same rationale.
enum qcmap_msgr_wwan_status_enum_v01 { QCMAP_WWAN_STATUS_PLACEHOLDER = 0 };

// Net policy struct: 120 bytes. Layout will be reverse-engineered
// from a live hex dump; we only need the type name here so g++
// mangles the arg correctly as P30qcmap_msgr_net_policy_info_v01.
struct qcmap_msgr_net_policy_info_v01 { uint8_t _raw[120]; };

// Indication callback signature from the constructor:
//   void (*)(qmi_client_struct*, unsigned int, void*, unsigned int, void*)
struct qmi_client_struct;
typedef void (*qcmap_ind_cb_t)(qmi_client_struct*, uint32_t, void*, uint32_t, void*);

class QCMAP_Client {
public:
	QCMAP_Client(qcmap_ind_cb_t ind_cb);
	~QCMAP_Client();

	// -- the ones we need first (simple arg shapes) --
	int GetRoaming(uint8_t* allowed, qmi_error_type_v01* err);
	int SetRoaming(uint8_t  allowed, qmi_error_type_v01* err);
	int GetFirewall(uint8_t* enabled, uint8_t* pkts_allowed, qmi_error_type_v01* err);
	int SetFirewall(uint8_t  enabled, uint8_t  pkts_allowed, qmi_error_type_v01* err);
	int GetWWANStatus(qcmap_msgr_wwan_status_enum_v01* v4,
	                  qcmap_msgr_wwan_status_enum_v01* v6,
	                  qmi_error_type_v01* err);
	int GetIPv4State(uint8_t* state, qmi_error_type_v01* err);
	int GetIPv6State(uint8_t* state, qmi_error_type_v01* err);
	int GetWebserverWWANAccess(uint8_t* allowed, qmi_error_type_v01* err);
	int SetWebserverWWANAccess(uint8_t  allowed, qmi_error_type_v01* err);

	int GetWWANPolicy(qcmap_msgr_net_policy_info_v01* policy, qmi_error_type_v01* err);
};
