//go:build linux && !android && amd64 && cgo && hppet_remote

// SPDX-License-Identifier: AGPL-3.0-only
package main

/*
// Minimal Linux-PAM ABI for the cross-built worker. PAM and its policy are
// provided by the host OS. Do not substitute a fallback authentication stack.
#include <dlfcn.h>
#include <string.h>
#include <stdlib.h>

typedef struct pam_handle pam_handle_t;
struct pam_message {int msg_style; const char *msg;};
struct pam_response {char *resp; int resp_retcode;};
struct pam_conv {
    int (*conv)(int, const struct pam_message **, struct pam_response **, void *);
    void *appdata_ptr;
};
enum { PAM_PROMPT_ECHO_OFF=1,PAM_ERROR_MSG=3,PAM_TEXT_INFO=4,PAM_CONV_ERR=19,
       PAM_RHOST=4, PAM_USER=2, PAM_DISALLOW_NULL_AUTHTOK=1 };
struct supplied {const char *pw; int used;};
static int conversation(int n, const struct pam_message **messages,struct pam_response **out,void *data){
    struct supplied *s=data;
    if(n<1||n>16) return PAM_CONV_ERR;
    int prompt=-1;
    for(int i=0;i<n;i++){
        int style=messages[i]->msg_style;
        if(style==PAM_TEXT_INFO||style==PAM_ERROR_MSG)continue;
        if(style!=PAM_PROMPT_ECHO_OFF || s->used || prompt>=0)return PAM_CONV_ERR;
        prompt=i;
    }
    struct pam_response *r=calloc(n,sizeof(*r));
    if(!r)return PAM_CONV_ERR;
    if(prompt>=0){
        r[prompt].resp=strdup(s->pw);
        if(!r[prompt].resp){free(r);return PAM_CONV_ERR;}
        s->used=1;
    }
    *out=r;
    return 0;
}
static int check_login(const char *account,const char *peer,const char *pass) {
    void *lib=dlopen("libpam.so.0",RTLD_NOW|RTLD_LOCAL);
    if(!lib)return 0;
    int (*start)(const char*,const char*,const struct pam_conv*,pam_handle_t**)=dlsym(lib,"pam_start");
    int (*set)(pam_handle_t*,int,const void*)=dlsym(lib,"pam_set_item");
    int (*get)(const pam_handle_t*,int,const void**)=dlsym(lib,"pam_get_item");
    int (*auth)(pam_handle_t*,int)=dlsym(lib,"pam_authenticate");
    int (*acct)(pam_handle_t*,int)=dlsym(lib,"pam_acct_mgmt");
    int (*end)(pam_handle_t*,int)=dlsym(lib,"pam_end");
    int ok=0;
    struct supplied input={pass,0};
    struct pam_conv cv={conversation,&input};
    pam_handle_t *p=NULL;
    if(start&&set&&get&&auth&&acct&&end&&start("remote",account,&cv,&p)==0){
        int rc=set(p,PAM_RHOST,peer);
        if(!rc)rc=auth(p,PAM_DISALLOW_NULL_AUTHTOK);
        if(!rc)rc=acct(p,0);
        const void *user=NULL;
        ok=!rc&&input.used&&!get(p,PAM_USER,&user)&&user&&!strcmp(account,(const char*)user);
        end(p,rc);
    }
    dlclose(lib);
    return ok;
}
*/
import "C"

import (
	"bytes"
	"context"
	"os"
	"os/exec"
	"os/user"
	"time"
	"unsafe"
)

func lockedAccount(parent context.Context) (string, string) {
	ctx, cancel := context.WithTimeout(parent, 2*time.Second)
	defer cancel()
	u, err := user.Current()
	if err != nil || u.Username == "" || u.Uid == "0" {
		return "", ""
	}
	if st, e := os.Stat("/etc/pam.d/remote"); e != nil || !st.Mode().IsRegular() {
		return "", ""
	}
	return u.Username, localSession(ctx, true)
}

func checkSystemPassword(name, ip string, pw []byte) bool {
	if len(pw) == 0 || len(pw) > 512 || bytes.IndexByte(pw, 0) >= 0 {
		return false
	}
	u, peer := C.CString(name), C.CString(ip)
	defer C.free(unsafe.Pointer(u))
	defer C.free(unsafe.Pointer(peer))
	secret := make([]byte, len(pw)+1)
	copy(secret, pw)
	defer clear(secret)
	return C.check_login(u, peer, (*C.char)(unsafe.Pointer(&secret[0]))) != 0
}

func authenticateDesktop(parent context.Context, account, id, ip string, pw []byte, valid func() bool) bool {
	ctx, cancel := context.WithTimeout(parent, 8*time.Second)
	defer cancel()
	if id == "" || localSession(ctx, true) != id || !checkSystemPassword(account, ip, pw) {
		return false
	}
	clear(pw)
	// Revalidate the same locked local session after PAM. Only the desktop
	// can honor the standard logind request and confirm the resulting state.
	if !valid() || localSession(ctx, true) != id || exec.CommandContext(ctx, "/usr/bin/loginctl", "unlock-session", id).Run() != nil {
		return false
	}
	for ctx.Err() == nil {
		if activeDesktop() && localSession(ctx, false) == id {
			return true
		}
		time.Sleep(120 * time.Millisecond)
	}
	return false
}
