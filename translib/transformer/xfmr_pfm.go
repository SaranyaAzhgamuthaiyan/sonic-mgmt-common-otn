package transformer

import (
	"encoding/json"
	"errors"
	"fmt"
	"github.com/Azure/sonic-mgmt-common/translib/db"
	"github.com/Azure/sonic-mgmt-common/translib/ocbinds"
	log "github.com/golang/glog"
	ygot "github.com/openconfig/ygot/ygot"
	"strconv"
	"strings"
)

const (
	OC_COMPONENT_TBL = "OC_COMPONENT"
	OCH_TBL          = "OCH"
	TRANSCEIVER_TBL  = "TRANSCEIVER"
)

func init() {
	/* Table transformer for tables in component container*/
	XlateFuncBind("pfm_table_xfmr", pfm_table_xfmr)

	/* Key transformer for OC_COMPONENT_TABLE table*/
	XlateFuncBind("YangToDb_component_key_xfmr", YangToDb_component_key_xfmr)
	XlateFuncBind("DbToYang_component_key_xfmr", DbToYang_component_key_xfmr)

	/* Field transformer for OC_COMPONENT_TABLE table*/
	XlateFuncBind("YangToDb_component_field_xfmr", YangToDb_component_field_xfmr)
	XlateFuncBind("DbToYang_component_field_xfmr", DbToYang_component_field_xfmr)

	/* Key transformer for transceiver table*/
	XlateFuncBind("YangToDb_pfm_transceiver_key_xfmr", YangToDb_pfm_transceiver_key_xfmr)
	XlateFuncBind("DbToYang_pfm_transceiver_key_xfmr", DbToYang_pfm_transceiver_key_xfmr)

	XlateFuncBind("pfm_post_xfmr", pfm_post_xfmr)

	/* Get Namespace transformer for components container*/
	XlateFuncBind("pfm_get_namespace_xfmr", pfm_get_namespace_xfmr)

}

var YangToDb_component_key_xfmr KeyXfmrYangToDb = func(inParams XfmrParams) (string, error) {

	log.Infof("YangToDb_component_key_xfmr: root: ", inParams.ygRoot,
		", uri: ", inParams.uri)
	pathInfo := NewPathInfo(inParams.uri)
	ochkey := pathInfo.Var("name")
	log.Infof("YangToDb_component_key_xfmr: :", ochkey)

	return ochkey, nil
}

var DbToYang_component_key_xfmr KeyXfmrDbToYang = func(inParams XfmrParams) (map[string]interface{}, error) {

	rmap := make(map[string]interface{}, 1)
	log.Infof("DbToYang_component_key_xfmr: ", inParams.key)
	rmap["name"] = inParams.key

	return rmap, nil
}

var YangToDb_component_field_xfmr FieldXfmrYangToDb = func(inParams XfmrParams) (map[string]string, error) {

	rmap := make(map[string]string)
	rmap["NULL"] = "NULL"

	return rmap, nil
}

var DbToYang_component_field_xfmr FieldXfmrDbtoYang = func(inParams XfmrParams) (map[string]interface{}, error) {

	rmap := make(map[string]interface{})
	rmap["name"] = inParams.key

	return rmap, nil
}

// pfmChildTableFromUri returns TRANSCEIVER when the URI is at or below the
// transceiver container, else "".
func pfmChildTableFromUri(uri string) string {
	xpath, _, err := XfmrRemoveXPATHPredicates(uri)
	if err != nil {
		xpath = uri
	}
	for _, seg := range strings.Split(xpath, "/") {
		if idx := strings.Index(seg, ":"); idx >= 0 {
			seg = seg[idx+1:]
		}
		switch seg {
		case "transceiver":
			return TRANSCEIVER_TBL
		case "optical-channel":
			return OCH_TBL
		}
	}
	return ""
}

// pfmChildDeleteTarget returns the child table of a DELETE URI and whether it
// removes the whole child (container or its config) rather than a deeper node.
func pfmChildDeleteTarget(uri string) (string, bool) {
	xpath, _, err := XfmrRemoveXPATHPredicates(uri)
	if err != nil {
		xpath = uri
	}
	segs := strings.Split(strings.Trim(xpath, "/"), "/")
	for i, seg := range segs {
		if idx := strings.Index(seg, ":"); idx >= 0 {
			seg = seg[idx+1:]
		}
		var tbl string
		switch seg {
		case "transceiver":
			tbl = TRANSCEIVER_TBL
		case "optical-channel":
			tbl = OCH_TBL
		default:
			continue
		}
		rest := segs[i+1:]
		whole := len(rest) == 0 || (len(rest) == 1 && rest[0] == "config")
		return tbl, whole
	}
	return "", false
}

// pfmDropPendingDelete removes tbl/key from the DELETE map queued by a PUT, so
// the existing row is kept.
func pfmDropPendingDelete(inParams XfmrParams, tbl string, key string) {
	delMap := inParams.subOpDataMap[DELETE]
	if delMap == nil || *delMap == nil {
		return
	}
	dbMap := (*delMap)[inParams.curDb]
	if dbMap == nil || dbMap[tbl] == nil {
		return
	}
	delete(dbMap[tbl], key)
	// An empty instance map means delete the whole table. Remove it so a
	// PUT of one component does not wipe every OC_COMPONENT row.
	if len(dbMap[tbl]) == 0 {
		delete(dbMap, tbl)
	}
}

// pfmIsChildInstanceKey reports a component-row key. Channel keys look like
// "name|CH-1" and are not OC_COMPONENT keys.
func pfmIsChildInstanceKey(key string) bool {
	return key != "" && !strings.Contains(key, "|")
}

// PfmComponentRowExists reports whether OC_COMPONENT|name is already stored.
// Tests replace it. The default reads Config DB through the request handle.
var PfmComponentRowExists = func(d *db.DB, name string) bool {
	if d == nil || name == "" {
		return false
	}
	existing, err := d.GetEntry(&db.TableSpec{Name: OC_COMPONENT_TBL}, db.Key{Comp: []string{name}})
	return err == nil && existing.IsPopulated()
}

func pfmDropComponentWrite(rows map[string]map[string]db.Value, name string) {
	if rows == nil || rows[OC_COMPONENT_TBL] == nil {
		return
	}
	delete(rows[OC_COMPONENT_TBL], name)
	if len(rows[OC_COMPONENT_TBL]) == 0 {
		delete(rows, OC_COMPONENT_TBL)
	}
}

// pfmEnsureComponentRow keeps OC_COMPONENT|name in the same request as the
// child row. A new row is written with the child operation. An existing row
// is not replaced: REPLACE SetEntry would delete the stored list-key field
// "name", and CVL rejects that. The queued delete of that key is cancelled
// either way, including an empty table entry that would delete every component.
func pfmEnsureComponentRow(inParams XfmrParams, res map[string]map[string]db.Value, name string) {
	if res == nil {
		return
	}
	pfmDropPendingDelete(inParams, OC_COMPONENT_TBL, name)
	if PfmComponentRowExists(inParams.d, name) && inParams.oper == REPLACE {
		log.Infof("pfmEnsureComponentRow: keeping existing OC_COMPONENT|%v", name)
		pfmDropComponentWrite(res, name)
		if inParams.dbDataMap != nil && *inParams.dbDataMap != nil {
			pfmDropComponentWrite((*inParams.dbDataMap)[inParams.curDb], name)
		}
		return
	}
	if res[OC_COMPONENT_TBL] == nil {
		res[OC_COMPONENT_TBL] = make(map[string]db.Value)
	}
	fields := map[string]string{}
	if cur, ok := res[OC_COMPONENT_TBL][name]; ok {
		for k, v := range cur.Field {
			if k == "name" || k == "NULL" {
				continue
			}
			fields[k] = v
		}
	}
	if len(fields) == 0 {
		fields["NULL"] = "NULL"
	}
	log.Infof("pfmEnsureComponentRow: OC_COMPONENT|%v fields %v", name, fields)
	res[OC_COMPONENT_TBL][name] = db.Value{Field: fields}
}

// pfmMirrorChildWrites copies each populated OCH and TRANSCEIVER instance
// from src into OC_COMPONENT in dest. A key handled by an earlier map is skipped.
func pfmMirrorChildWrites(inParams XfmrParams, src, dest map[string]map[string]db.Value, done map[string]struct{}) {
	if src == nil || dest == nil {
		return
	}
	for _, tbl := range []string{OCH_TBL, TRANSCEIVER_TBL} {
		for key, val := range src[tbl] {
			if !pfmIsChildInstanceKey(key) || !val.IsPopulated() {
				continue
			}
			if _, ok := done[key]; ok {
				continue
			}
			done[key] = struct{}{}
			log.Infof("pfmSyncChildComponent: pairing OC_COMPONENT with %v|%v", tbl, key)
			pfmEnsureComponentRow(inParams, dest, key)
		}
	}
}

// pfmSyncChildComponent keeps OC_COMPONENT aligned with each OCH and
// TRANSCEIVER instance. CREATE, UPDATE, and REPLACE of a missing component
// write that row in the same operation. REPLACE of a row that is already
// stored cancels the queued delete and leaves the hash in place. DELETE
// removes the component unless the other child table still has the key.
func pfmSyncChildComponent(inParams XfmrParams, res map[string]map[string]db.Value) {
	if res == nil {
		return
	}
	switch inParams.oper {
	case CREATE, UPDATE, REPLACE:
		done := map[string]struct{}{}
		pfmMirrorChildWrites(inParams, res, res, done)
		for _, op := range []Operation{CREATE, UPDATE, REPLACE} {
			opMap := inParams.subOpDataMap[op]
			if opMap == nil || *opMap == nil {
				continue
			}
			dbMap := (*opMap)[inParams.curDb]
			pfmMirrorChildWrites(inParams, dbMap, dbMap, done)
		}
	case DELETE:
		tbl, whole := pfmChildDeleteTarget(inParams.requestUri)
		if tbl != "" && whole {
			name := NewPathInfo(inParams.requestUri).Var("name")
			if pfmIsChildInstanceKey(name) {
				if res[tbl] == nil {
					res[tbl] = make(map[string]db.Value)
				}
				log.Infof("pfmSyncChildComponent: deleting %v|%v", tbl, name)
				res[tbl][name] = db.Value{}
			}
		}
		for _, child := range []string{OCH_TBL, TRANSCEIVER_TBL} {
			for key, val := range res[child] {
				if !pfmIsChildInstanceKey(key) || val.IsPopulated() {
					continue
				}
				pfmDeleteComponentWithChild(inParams, res, child, key)
			}
		}
	}
}

func pfmDeleteComponentWithChild(inParams XfmrParams, res map[string]map[string]db.Value, childTbl, key string) {
	if pfmOtherChildKept(inParams.d, res, childTbl, key) {
		log.Infof("pfmSyncChildComponent: keeping OC_COMPONENT|%v, sibling of %v still exists", key, childTbl)
		pfmDropPendingDelete(inParams, OC_COMPONENT_TBL, key)
		if row, ok := res[OC_COMPONENT_TBL][key]; ok && !row.IsPopulated() {
			delete(res[OC_COMPONENT_TBL], key)
			if len(res[OC_COMPONENT_TBL]) == 0 {
				delete(res, OC_COMPONENT_TBL)
			}
		}
		return
	}
	if res[OC_COMPONENT_TBL] == nil {
		res[OC_COMPONENT_TBL] = make(map[string]db.Value)
	}
	log.Infof("pfmSyncChildComponent: deleting OC_COMPONENT|%v with %v", key, childTbl)
	res[OC_COMPONENT_TBL][key] = db.Value{}
}

func pfmOtherChildKept(d *db.DB, res map[string]map[string]db.Value, skipTbl, key string) bool {
	for _, tbl := range []string{OCH_TBL, TRANSCEIVER_TBL} {
		if tbl == skipTbl {
			continue
		}
		if row, ok := res[tbl][key]; ok {
			if row.IsPopulated() {
				return true
			}
			continue
		}
		if d == nil {
			continue
		}
		e, err := d.GetEntry(&db.TableSpec{Name: tbl}, db.Key{Comp: []string{key}})
		if err == nil && e.IsPopulated() {
			return true
		}
	}
	return false
}

// PfmTestParams builds the request passed to the hooks below.
// xfmr_pfm_test.go is an external test package, so it cannot set XfmrParams fields.
func PfmTestParams(oper Operation, requestURI string, res map[string]map[string]db.Value, sub map[Operation]*RedisDbMap) XfmrParams {
	dbMap := map[db.DBNum]map[string]map[string]db.Value{db.ConfigDB: res}
	return XfmrParams{
		curDb:        db.ConfigDB,
		oper:         oper,
		uri:          requestURI,
		requestUri:   requestURI,
		subOpDataMap: sub,
		dbDataMap:    &dbMap,
	}
}

func PfmSyncChildComponent(inParams XfmrParams, res map[string]map[string]db.Value) {
	pfmSyncChildComponent(inParams, res)
}

func PfmPostXfmr(inParams XfmrParams) error {
	return pfm_post_xfmr(inParams)
}

func PfmChildTableFromUri(uri string) string {
	return pfmChildTableFromUri(uri)
}

var pfm_table_xfmr TableXfmrFunc = func(inParams XfmrParams) ([]string, error) {
	var tblList []string
	pathInfo := NewPathInfo(inParams.uri)
	name := pathInfo.Var("name")

	log.Infof("Pfm_table_xfmr inParams.d:%v uri:%v", inParams.d, inParams.uri)

	// Determine the suffix based on DBNo
	suffix := ""
	if inParams.d != nil && inParams.d.Opts.DBNo == db.StateDB {
		suffix = "_TABLE"
	}

	if childTbl := pfmChildTableFromUri(inParams.uri); childTbl != "" {
		tblList = append(tblList, childTbl+suffix)
		log.Info("Pfm_table_xfmr child tblList= ", tblList)
		return tblList, nil
	}

	// Base entries for the case when name is empty
	baseEntries := []string{"FAN", "PSU", "CU", "CHASSIS", "OC_COMPONENT"}

	if len(name) == 0 {
		// Append the suffix
		tblName := "OC_COMPONENT" + suffix
		tblList = append(tblList, tblName)
		log.Info("Pfm_table_xfmr NO KEY tblList= ", tblList)
		return tblList, nil
	}

	// Check the prefix and append the corresponding entry
	for _, entry := range baseEntries {
		if strings.HasPrefix(name, entry) {
			tblList = append(tblList, entry)
			break
		}
	}

	// If no prefix matched, default to OC_COMPONENT
	if len(tblList) == 0 {
		tblList = append(tblList, "OC_COMPONENT")
	}

	// Append "_TABLE" if its STATE_DB
	if len(tblList) > 0 && suffix != "" {
		tblList[len(tblList)-1] += suffix
	}

	log.Info("Pfm_table_xfmr tblList= ", tblList)
	return tblList, nil
}

var YangToDb_pfm_transceiver_key_xfmr KeyXfmrYangToDb = func(inParams XfmrParams) (string, error) {

	log.Infof("YangToDb_pfm_transceiver_key_xfmr : root: ", inParams.ygRoot,
		", uri: ", inParams.uri)
	pathInfo := NewPathInfo(inParams.uri)

	key := pathInfo.Var("name")
	index := pathInfo.Var("index")

	if strings.Contains(inParams.uri, "/channel") {
		if index != "" {
			if strings.Contains(index, "CH") {
				key += "|" + index
			} else {
				key += "|CH-" + index
			}
		}
	}

	log.Infof("YangToDb_pfm_transceiver_key_xfmr : key:", key)

	return key, nil
}

var DbToYang_pfm_transceiver_key_xfmr KeyXfmrDbToYang = func(inParams XfmrParams) (map[string]interface{}, error) {

	log.Info("DbToYang_pfm_transceiver_key_xfmr:  ", inParams.key)
	rmap := make(map[string]interface{}, 1)
	if strings.Contains(inParams.uri, "/channel") {
		TableKeys := strings.Split(inParams.key, "|")
		if len(TableKeys) < 2 {
			log.Errorf("length of Table Key is less than 2: %v", TableKeys)
			return nil, errors.New("length of Table Key is less than 2")
		}

		indexKey := strings.Split(TableKeys[1], "-")
		if len(indexKey) < 2 {
			log.Errorf("length of Index Key is less than 2: %v", indexKey)
			return nil, errors.New("length of Index Key is less than 2")
		}

		index, err := strconv.ParseUint(indexKey[1], 10, 16)
		if err != nil {
			log.Errorf("Error parsing index: %v", err)
			return nil, err
		}
		rmap["index"] = index
	} else {
		rmap["name"] = inParams.key
	}

	log.Info("DbToYang_pfm_transceiver_key_xfmr:  rmap", rmap)
	return rmap, nil
}

// isPfmComponentInstanceDelete reports DELETE on a single list entry
// /openconfig-platform:components/component[name=...] with no child subtree.
func isPfmComponentInstanceDelete(requestUri string) bool {
	const marker = "/component[name="
	idx := strings.Index(requestUri, marker)
	if idx < 0 {
		return false
	}
	rest := requestUri[idx+len(marker):]
	closeIdx := strings.Index(rest, "]")
	if closeIdx < 0 {
		return false
	}
	suffix := strings.TrimSpace(rest[closeIdx+1:])
	suffix = strings.TrimSuffix(suffix, "/")
	return suffix == ""
}

var pfm_post_xfmr PostXfmrFunc = func(inParams XfmrParams) error {

	if inParams.dbDataMap == nil || *inParams.dbDataMap == nil {
		return fmt.Errorf("dbDataMap is nil")
	}

	retDbDataMap := (*inParams.dbDataMap)[inParams.curDb]
	if retDbDataMap == nil {
		retDbDataMap = make(map[string]map[string]db.Value)
		(*inParams.dbDataMap)[inParams.curDb] = retDbDataMap
	}

	log.Infof("pfm_post_xfmr: Entering Request URI path = %v", inParams.requestUri)

	// OCH and TRANSCEIVER each keep a matching OC_COMPONENT row.
	pfmSyncChildComponent(inParams, retDbDataMap)

	if inParams.oper == DELETE {
		pathInfo := NewPathInfo(inParams.requestUri)
		keyName := pathInfo.Var("name")
		_, childWholeRow := pfmChildDeleteTarget(inParams.requestUri)

		if !childWholeRow && keyName == "" {
			log.Infof("pfm_post_xfmr: DELETE ALL detected, wiping OC_COMPONENT, OCH and TRANSCEIVER")
			retDbDataMap[OC_COMPONENT_TBL] = make(map[string]db.Value)
			retDbDataMap[OCH_TBL] = make(map[string]db.Value)
			retDbDataMap[TRANSCEIVER_TBL] = make(map[string]db.Value)
		}
		// Main delete xlate may enumerate all OC_COMPONENT keys; keep only this component.
		if keyName != "" && isPfmComponentInstanceDelete(inParams.requestUri) {
			log.Infof("pfm_post_xfmr: Restrict OC_COMPONENT delete to key %v", keyName)
			retDbDataMap[OC_COMPONENT_TBL] = map[string]db.Value{keyName: db.Value{}}

			if inParams.d != nil {
				for _, childTbl := range []string{OCH_TBL, TRANSCEIVER_TBL} {
					existing, err := inParams.d.GetEntry(&db.TableSpec{Name: childTbl}, db.Key{Comp: []string{keyName}})
					if err == nil && existing.IsPopulated() {
						log.Infof("pfm_post_xfmr: Also deleting key %v from %v", keyName, childTbl)
						retDbDataMap[childTbl] = map[string]db.Value{keyName: db.Value{}}
					}
				}
			}
		}
	}
	log.Infof("pfm_post_xfmr: Updated dbDataMap: %+v", retDbDataMap)
	return nil
}

var pfm_get_namespace_xfmr GetNamespaceFunc = func(inParams XfmrParams) ([]NamespacePayload, error) {

	log.Infof("pfm_get_namespace_xfmr: inParams:%v ", inParams)

	pathInfo := NewPathInfo(inParams.uri)
	key := pathInfo.Var("name")
	if key != "" && key != "*" {
		dbName := db.GetMDBNameFromEntity(key)
		log.Infof("pfm_get_namespace_xfmr: key: %v dbName: %v", key, dbName)

		payloads := []map[string]interface{}{}
		if len(inParams.body) > 0 {
			var raw interface{}
			if err := json.Unmarshal(inParams.body, &raw); err != nil {
				return nil, err
			}
			switch val := raw.(type) {
			case map[string]interface{}:
				payloads = append(payloads, val)
			case []interface{}:
				for _, item := range val {
					m, ok := item.(map[string]interface{})
					if !ok {
						return nil, fmt.Errorf("Invalid JSON payload: %v", string(inParams.body))
					}
					payloads = append(payloads, m)
				}
			default:
				return nil, fmt.Errorf("Unsupported JSON structure in payload")
			}
		}
		return []NamespacePayload{{Namespace: dbName, Payloads: payloads, Key: key}}, nil
	}

	type payloadWithKey struct {
		payload map[string]interface{}
		key     string
	}
	nsPayloadMap := make(map[string][]payloadWithKey)

	var containerPrefix string
	if inParams.body != nil {
		bodyStr := string(inParams.body)
		if idx := strings.Index(bodyStr, "["); idx != -1 {
			containerPrefix = strings.TrimRight(bodyStr[:idx], ": \t\r\n")
		}
	}

	if inParams.ygRoot != nil && containerPrefix != "" {
		if deviceObj, ok := (*inParams.ygRoot).(*ocbinds.Device); ok && deviceObj.Components != nil {
			for compName, comp := range deviceObj.Components.Component {
				dbName := db.GetMDBNameFromEntity(compName)

				entityJson, err := ygot.EmitJSON(comp, &ygot.EmitJSONConfig{
					Format:         ygot.RFC7951,
					Indent:         "",
					SkipValidation: true,
				})
				if err != nil {
					log.Errorf("pfm_get_namespace_xfmr: failed to marshal component %v: %v", compName, err)
					continue
				}

				openBraces := strings.Count(containerPrefix, "{")
				finalJson := fmt.Sprintf("%s:[%s]%s", containerPrefix, entityJson, strings.Repeat("}", openBraces))

				var finalMap map[string]interface{}
				if err := json.Unmarshal([]byte(finalJson), &finalMap); err != nil {
					log.Errorf("pfm_get_namespace_xfmr: failed to unmarshal payload for %v: %v", compName, err)
					continue
				}
				nsPayloadMap[dbName] = append(nsPayloadMap[dbName], payloadWithKey{payload: finalMap, key: compName})
			}
		}
	}

	if len(nsPayloadMap) == 0 {
		log.Infof("pfm_get_namespace_xfmr: no specific key found, using '*' to include all namespaces")
		return []NamespacePayload{{Namespace: "*", Payloads: []map[string]interface{}{}, Key: "*"}}, nil
	}

	var result []NamespacePayload
	for ns, list := range nsPayloadMap {
		nsPayloads := make([]map[string]interface{}, 0, len(list))
		for _, pwk := range list {
			nsPayloads = append(nsPayloads, pwk.payload)
		}
		result = append(result, NamespacePayload{
			Namespace: ns,
			Payloads:  []map[string]interface{}{mergeNsPayloads(nsPayloads)},
			Key:       list[0].key,
			Commited:  false,
		})
	}

	log.Infof("pfm_get_namespace_xfmr: Final result: %+v", result)
	return result, nil
}
