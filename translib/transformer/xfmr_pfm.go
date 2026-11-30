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

var pfm_table_xfmr TableXfmrFunc = func(inParams XfmrParams) ([]string, error) {
	var tblList []string
	pathInfo := NewPathInfo(inParams.uri)
	name := pathInfo.Var("name")

	log.Infof("Pfm_table_xfmr inParams.d:%v ", inParams.d)

	// Determine the suffix based on DBNo
	suffix := ""
	if inParams.d.Opts.DBNo == db.StateDB {
		suffix = "_TABLE"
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

	// ---------- CREATE ----------
	if inParams.oper == CREATE {
		if strings.Contains(inParams.requestUri, "components") {
			for _, table := range []string{TRANSCEIVER_TBL} {
				if retDbDataMap[table] == nil || len(retDbDataMap[table]) == 0 {
					continue
				}

				if retDbDataMap[OC_COMPONENT_TBL] == nil {
					retDbDataMap[OC_COMPONENT_TBL] = make(map[string]db.Value)
				}

				for keyName := range retDbDataMap[table] {
					// Only add if not already present in dbDataMap
					if _, exists := retDbDataMap[OC_COMPONENT_TBL][keyName]; exists {
						continue
					}
					// Skip empty OC_COMPONENT if the key already exists in Redis.
					if inParams.d != nil {
						existing, err := inParams.d.GetEntry(&db.TableSpec{Name: OC_COMPONENT_TBL}, db.Key{Comp: []string{keyName}})
						if err == nil && existing.IsPopulated() {
							log.Infof("pfm_post_xfmr: Skipping OC_COMPONENT add for existing key %v", keyName)
							continue
						}
					}
					log.Infof("pfm_post_xfmr: Adding key %v to OC_COMPONENT_TBL", keyName)
					retDbDataMap[OC_COMPONENT_TBL][keyName] = db.Value{} // empty value marks new entry
				}
			}
		}
	}

	// ---------- DELETE ----------
	if inParams.oper == DELETE {
		pathInfo := NewPathInfo(inParams.requestUri)
		keyName := pathInfo.Var("name")

		// Determine table based on URI (similar to original logic)
		var tableTsName string
		switch {
		case strings.Contains(inParams.requestUri, "TRANSCEIVER") && strings.Contains(inParams.requestUri, "transceiver"):
			tableTsName = OC_COMPONENT_TBL
		case strings.Contains(inParams.requestUri, "TRANSCEIVER") && !strings.Contains(inParams.requestUri, "transceiver"):
			tableTsName = TRANSCEIVER_TBL
		}

		if tableTsName != "" {
			if retDbDataMap[tableTsName] == nil {
				retDbDataMap[tableTsName] = make(map[string]db.Value)
			}

			if keyName != "" {
				log.Infof("pfm_post_xfmr: Marking key %v in %v for deletion", keyName, tableTsName)
				retDbDataMap[tableTsName][keyName] = db.Value{} // marks deletion
			} else {
				log.Infof("pfm_post_xfmr: Clearing all entries in table %v", tableTsName)
				retDbDataMap[tableTsName] = make(map[string]db.Value) // clears table
			}
		}
		//DELETE ALL CASE
		if tableTsName == "" && keyName == "" {
			log.Infof("pfm_post_xfmr: DELETE ALL detected, wiping OC_COMPONENT and TRANSCEIVER tables")
			retDbDataMap[OC_COMPONENT_TBL] = make(map[string]db.Value)
			retDbDataMap[TRANSCEIVER_TBL] = make(map[string]db.Value)
		}
	}
	log.Infof("pfm_post_xfmr: Updated dbDataMap: %+v", retDbDataMap)
	return nil
}

// pfm_get_namespace_xfmr returns the namespace(s) that serve a request on the
// components container. A request for a single component is routed to the
// namespace of that component; a request carrying several components is split
// per namespace; anything else is sent to all namespaces ("*").
var pfm_get_namespace_xfmr GetNamespaceFunc = func(inParams XfmrParams) ([]NamespacePayload, error) {

	log.Infof("pfm_get_namespace_xfmr: inParams:%v ", inParams)

	// Request addressed to one component (key present in the URI).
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

	// Request carrying several components: split them per namespace.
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
