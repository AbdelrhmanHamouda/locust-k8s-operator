/*
Copyright 2026.

Licensed under the Apache License, Version 2.0 (the "License");
you may not use this file except in compliance with the License.
You may obtain a copy of the License at

    http://www.apache.org/licenses/LICENSE-2.0

Unless required by applicable law or agreed to in writing, software
distributed under the License is distributed on an "AS IS" BASIS,
WITHOUT WARRANTIES OR CONDITIONS OF ANY KIND, either express or implied.
See the License for the specific language governing permissions and
limitations under the License.
*/

package controller

import (
	"sync"
	"time"

	batchv1 "k8s.io/api/batch/v1"
	corev1 "k8s.io/api/core/v1"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/apimachinery/pkg/types"
	"sigs.k8s.io/controller-runtime/pkg/client"
	"sigs.k8s.io/controller-runtime/pkg/event"

	"github.com/AbdelrhmanHamouda/locust-k8s-operator/internal/resources"
)

// missingJobGracePeriod is how long to wait for the deletion event of a Job that
// no longer exists. The cache drops a Job slightly before the event arrives, and
// after an operator restart the event never comes.
const missingJobGracePeriod = 10 * time.Second

// deletedJobs remembers the last state of Jobs that were deleted. A Job with a
// short TTL can finish and be deleted before the operator reconciles it. The
// deletion event still carries its result.
//
// The same goes for master pods. If one is deleted while it runs, Kubernetes 1.31 or
// later marks its Job as finished only when the pod is in a terminal phase or gone,
// and only the pod says how Locust ended.
//
// It also remembers that a master pod was stopped. A reconcile can come too late to
// see that, and a pod that is deleted after Locust ended looks the same then.
//
// It lives in memory only. If the operator is not running when a Job is deleted,
// the last state of that Job is unknown.
type deletedJobs struct {
	mu         sync.Mutex
	jobs       map[types.NamespacedName]map[string]deletedJob // by LocustTest, then by Job name
	masterPods map[types.NamespacedName]*corev1.Pod           // by LocustTest
	stops      map[types.NamespacedName]recordedPodStop       // by LocustTest
}

// recordedPodStop says why a master pod was stopped before Locust ended.
type recordedPodStop struct {
	job types.UID // that controls the pod
	why string    // a sentence
}

type deletedJob struct {
	owner        types.UID    // of the LocustTest
	missingSince time.Time    // zero once a deletion event arrived
	job          *batchv1.Job // last state, nil if unknown
}

// record stores the last state of a Job from its deletion event. The event also
// queues the owning LocustTest, whose reconcile uses or forgets the entry.
func (d *deletedJobs) record(e event.DeleteEvent) {
	job, ok := e.Object.(*batchv1.Job)
	if !ok {
		return
	}
	owner := metav1.GetControllerOf(job)
	if owner == nil || !isLocustTest(owner) {
		return
	}

	entry := deletedJob{owner: owner.UID, job: job}
	if e.DeleteStateUnknown && (observedJob{job: job}).finished() == "" {
		// The watch missed the deletion. The Job may have finished after the
		// last state it saw.
		entry.job = nil
	}

	d.mu.Lock()
	defer d.mu.Unlock()
	d.store(types.NamespacedName{Namespace: job.Namespace, Name: owner.Name}, job.Name, entry)
}

// recordPod stores the last state of a master pod from its deletion event. The
// event also queues the test that mapPodToLocustTest names.
func (d *deletedJobs) recordPod(e event.DeleteEvent) {
	test, pod := masterPodOf(e.Object)
	if pod == nil {
		return
	}
	if pod.DeletionTimestamp == nil && locustStatus(pod).State.Terminated == nil {
		return // the watch missed how it ended
	}

	d.mu.Lock()
	defer d.mu.Unlock()
	if d.masterPods == nil {
		d.masterPods = map[types.NamespacedName]*corev1.Pod{}
	}
	d.masterPods[test] = pod
}

// recordStop notes why a master pod is being stopped if Locust has not ended yet.
func (d *deletedJobs) recordStop(obj client.Object) {
	test, pod := masterPodOf(obj)
	if pod == nil || pod.DeletionTimestamp == nil || locustStatus(pod).State.Terminated != nil {
		return
	}

	d.mu.Lock()
	defer d.mu.Unlock()
	if d.stops == nil {
		d.stops = map[types.NamespacedName]recordedPodStop{}
	}
	d.stops[test] = recordedPodStop{job: metav1.GetControllerOfNoCopy(pod).UID, why: newUnknownExit(pod).describeStop()}
}

// masterPodOf returns the object and its test if it is a master pod, or else nil.
func masterPodOf(obj client.Object) (types.NamespacedName, *corev1.Pod) {
	pod, ok := obj.(*corev1.Pod)
	if !ok {
		return types.NamespacedName{}, nil
	}
	test := types.NamespacedName{Namespace: pod.Namespace, Name: pod.Labels[resources.LabelTestName]}
	if !isLocust(pod, resources.NodeName(test.Name, resources.Master)) {
		return types.NamespacedName{}, nil
	}
	return test, pod
}

// whyStopped returns what recordStop noted about the pod of this master Job, or "".
func (d *deletedJobs) whyStopped(test types.NamespacedName, master observedJob) string {
	d.mu.Lock()
	defer d.mu.Unlock()
	if stop := d.stops[test]; master.job != nil && stop.job == master.job.UID {
		return stop.why
	}
	return ""
}

// addMasterPod adds the last state of the master pod if the pod no longer exists.
func (d *deletedJobs) addMasterPod(test types.NamespacedName, master observedJob, pods *testPods) {
	d.mu.Lock()
	defer d.mu.Unlock()
	if pod := d.masterPods[test]; pod != nil && len(pods.master) == 0 && master.controls(pod) {
		pods.master, pods.masterGone = []corev1.Pod{*pod}, true
	}
}

// has reports whether there is an entry for this Job of the test.
func (d *deletedJobs) has(test types.NamespacedName, owner types.UID, name string) bool {
	d.mu.Lock()
	defer d.mu.Unlock()
	entry, ok := d.jobs[test][name]
	return ok && entry.owner == owner
}

// lookup is called for a Job that cannot be found. It returns the last state of
// the Job, if known, and whether to treat the Job as gone. It does not until the
// deletion event arrived or the grace period passed.
func (d *deletedJobs) lookup(test types.NamespacedName, owner types.UID, name string, now time.Time) (job *batchv1.Job, gone bool) {
	// One lock for both steps: a deletion event that arrives in between must not
	// be overwritten.
	d.mu.Lock()
	defer d.mu.Unlock()

	entry, ok := d.jobs[test][name]
	if !ok || entry.owner != owner {
		d.store(test, name, deletedJob{owner: owner, missingSince: now})
		return nil, false
	}
	return entry.job, entry.missingSince.IsZero() || now.Sub(entry.missingSince) >= missingJobGracePeriod
}

// store must be called with the lock held.
func (d *deletedJobs) store(test types.NamespacedName, name string, entry deletedJob) {
	if d.jobs == nil {
		d.jobs = map[types.NamespacedName]map[string]deletedJob{}
	}
	if d.jobs[test] == nil {
		d.jobs[test] = map[string]deletedJob{}
	}
	d.jobs[test][name] = entry
}

// forget drops everything known about the Jobs and the master pod of a LocustTest.
func (d *deletedJobs) forget(test types.NamespacedName) {
	d.mu.Lock()
	defer d.mu.Unlock()
	delete(d.jobs, test)
	delete(d.masterPods, test)
	delete(d.stops, test)
}
