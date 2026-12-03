package misc

import (
	"testing"
	"time"

	"cloud.google.com/go/firestore"
	"github.com/google/go-cmp/cmp"
	"github.com/google/go-cmp/cmp/cmpopts"
	"google.golang.org/genproto/googleapis/type/latlng"
)

type Meta struct {
	CreatedAt time.Time  `json:"createdAt" firestore:"createdAt"`
	CreatedBy string     `json:"createdBy" firestore:"createdBy"`
	UpdatedAt time.Time  `json:"updatedAt" firestore:"updatedAt"`
	UpdatedBy string     `json:"updatedBy" firestore:"updatedBy"`
	DeletedAt *time.Time `json:"deletedAt" firestore:"deletedAt"`
	DeletedBy string     `json:"deletedBy" firestore:"deletedBy"`
	Version   int        `json:"version"   firestore:"version"`
}

type article struct {
	User      user    `json:"user"      firestore:"user"`
	Page      string  `json:"page"      firestore:"page"`
	Published bool    `json:"published" firestore:"published"`
	Subtitle  *string `json:"subtitle"  firestore:"subtitle"`
	Editor    *editor `json:"editor"    firestore:"editor"`
	Note      *string `json:"note"      firestore:",omitempty"`
	Meta
}

type editor struct {
	Name    string   `json:"name"    firestore:"name"`
	Profile *profile `json:"profile" firestore:"profile"`
}

type profile struct {
	Bio string `json:"bio" firestore:"bio"`
}

type user struct {
	Name       string     `json:"name"     firestore:"name"`
	Age        int        `json:"age"      firestore:"age"`
	BirthDay   *time.Time `json:"birthDay" firestore:"birthDay"`
	IsAdult    bool       `json:"isAdult"  firestore:"isAdult"`
	Address    address    `json:"address"  firestore:"address"`
	Occupation *string    `json:"occupation" firestore:"occupation"`
}

type address struct {
	LatLng *latlng.LatLng `json:"latLng"`
}

type articleUpdateParam struct {
	User      interface{}
	Page      interface{}
	Published interface{}
	Subtitle  interface{}
	Editor    interface{}
	Note      interface{}
	CreatedAt interface{}
	CreatedBy interface{}
	UpdatedAt interface{}
	UpdatedBy interface{}
	DeletedAt interface{}
	DeletedBy interface{}
	Version   interface{}
}

func Test_updateBuilder(t *testing.T) {
	type args struct {
		v     interface{}
		param *articleUpdateParam
	}

	unix := time.Unix(0, 0)
	age := time.Now().Year() - unix.Year()
	latLng := &latlng.LatLng{
		Latitude:  35.678803,
		Longitude: 139.756263,
	}
	occupation := "engineer"

	tests := []struct {
		name string
		args args
		want map[string]firestore.Update
	}{
		{
			args: args{
				v: article{},
				param: &articleUpdateParam{
					User: user{
						Name:     "john",
						Age:      age,
						BirthDay: &unix,
						IsAdult:  false,
						Address: address{
							LatLng: latLng,
						},
						Occupation: &occupation,
					},
					Page:      "section",
					Published: false,
					CreatedAt: unix,
					CreatedBy: "operator",
					UpdatedAt: unix,
					Version:   1,
				},
			},
			want: map[string]firestore.Update{
				"user.Name":           {FieldPath: firestore.FieldPath{"user", "name"}, Value: "john"},
				"user.Age":            {FieldPath: firestore.FieldPath{"user", "age"}, Value: age},
				"user.BirthDay":       {FieldPath: firestore.FieldPath{"user", "birthDay"}, Value: &unix},
				"user.address.LatLng": {FieldPath: firestore.FieldPath{"user", "address", "LatLng"}, Value: latLng},
				"user.Occupation":     {FieldPath: firestore.FieldPath{"user", "occupation"}, Value: &occupation},
				"Page":                {FieldPath: firestore.FieldPath{"page"}, Value: "section"},
				"Published":           {FieldPath: firestore.FieldPath{"published"}, Value: false},
				"CreatedAt":           {FieldPath: firestore.FieldPath{"createdAt"}, Value: unix},
				"CreatedBy":           {FieldPath: firestore.FieldPath{"createdBy"}, Value: "operator"},
				"UpdatedAt":           {FieldPath: firestore.FieldPath{"updatedAt"}, Value: unix},
				"Version":             {FieldPath: firestore.FieldPath{"version"}, Value: 1},
			},
		},
		{
			name: "omitted pointer fields are not updated",
			args: args{
				v: article{},
				param: &articleUpdateParam{
					Page: "section",
				},
			},
			want: map[string]firestore.Update{
				"Page": {FieldPath: firestore.FieldPath{"page"}, Value: "section"},
			},
		},
		{
			name: "pointer to struct is updated field by field",
			args: args{
				v: article{},
				param: &articleUpdateParam{
					Editor: &editor{Name: "jane"},
				},
			},
			want: map[string]firestore.Update{
				"editor.Name": {FieldPath: firestore.FieldPath{"editor", "name"}, Value: "jane"},
			},
		},
		{
			name: "pointer to non-struct",
			args: args{
				v: article{},
				param: &articleUpdateParam{
					Subtitle: &occupation,
				},
			},
			want: map[string]firestore.Update{
				"Subtitle": {FieldPath: firestore.FieldPath{"subtitle"}, Value: &occupation},
			},
		},
		{
			name: "tag without a name keeps the field name",
			args: args{
				v: article{},
				param: &articleUpdateParam{
					Note: &occupation,
				},
			},
			want: map[string]firestore.Update{
				"Note": {FieldPath: firestore.FieldPath{"Note"}, Value: &occupation},
			},
		},
	}

	for _, tt := range tests {
		tt := tt // escape: Using the variable on range scope `tt` in loop literal
		t.Run(tt.name, func(t *testing.T) {
			got := updateBuilder(tt.args.v, tt.args.param)
			if diff := cmp.Diff(got, tt.want, cmpopts.IgnoreUnexported(latlng.LatLng{})); diff != "" {
				t.Errorf("updateBuilder() = %v, want %v\n%s", got, tt.want, diff)
			}
		})
	}
}

func Test_updater(t *testing.T) {
	type args struct {
		v     interface{}
		param *articleUpdateParam
	}

	unix := time.Unix(0, 0)
	age := time.Now().Year() - unix.Year()
	latLng := &latlng.LatLng{
		Latitude:  35.678803,
		Longitude: 139.756263,
	}

	tests := []struct {
		name string
		args args
		want []firestore.Update
	}{
		{
			args: args{
				v: article{},
				param: &articleUpdateParam{
					User: user{
						Name:     "john",
						Age:      age,
						BirthDay: &unix,
						IsAdult:  false,
						Address: address{
							LatLng: latLng,
						},
					},
					Page:      "section",
					Published: false,
					CreatedAt: unix,
					CreatedBy: "operator",
					UpdatedAt: unix,
					Version:   1,
				},
			},
			want: []firestore.Update{
				{FieldPath: firestore.FieldPath{"createdAt"}, Value: unix},
				{FieldPath: firestore.FieldPath{"createdBy"}, Value: "operator"},
				{FieldPath: firestore.FieldPath{"page"}, Value: "section"},
				{FieldPath: firestore.FieldPath{"published"}, Value: false},
				{FieldPath: firestore.FieldPath{"updatedAt"}, Value: unix},
				{FieldPath: firestore.FieldPath{"user", "address", "LatLng"}, Value: latLng},
				{FieldPath: firestore.FieldPath{"user", "age"}, Value: age},
				{FieldPath: firestore.FieldPath{"user", "birthDay"}, Value: &unix},
				{FieldPath: firestore.FieldPath{"user", "name"}, Value: "john"},
				{FieldPath: firestore.FieldPath{"version"}, Value: 1},
			},
		},
		{
			args: args{
				v: article{},
				param: &articleUpdateParam{
					Page: "section",
				},
			},
			want: []firestore.Update{
				{FieldPath: firestore.FieldPath{"page"}, Value: "section"},
			},
		},
	}

	for _, tt := range tests {
		tt := tt // escape: Using the variable on range scope `tt` in loop literal
		t.Run(tt.name, func(t *testing.T) {
			got := updater(tt.args.v, tt.args.param)
			if diff := cmp.Diff(got, tt.want, cmpopts.IgnoreUnexported(latlng.LatLng{})); diff != "" {
				t.Errorf("updater() = %v, want %v\n%s", got, tt.want, diff)
			}
		})
	}
}

func Test_tagMap(t *testing.T) {
	type args struct {
		v interface{}
	}

	tests := []struct {
		name string
		args args
		want map[string]string
	}{
		{
			args: args{
				v: article{},
			},
			want: map[string]string{
				"CreatedAt":           "createdAt",
				"CreatedBy":           "createdBy",
				"DeletedAt":           "deletedAt",
				"DeletedBy":           "deletedBy",
				"Page":                "page",
				"Published":           "published",
				"UpdatedAt":           "updatedAt",
				"UpdatedBy":           "updatedBy",
				"Version":             "version",
				"user.Age":            "user.age",
				"user.BirthDay":       "user.birthDay",
				"user.IsAdult":        "user.isAdult",
				"user.Name":           "user.name",
				"user.address.LatLng": "user.address.LatLng",
				"user.Occupation":     "user.occupation",
				"Subtitle":            "subtitle",
				"Note":                "Note",
				"editor.Name":         "editor.name",
				"editor.profile.Bio":  "editor.profile.bio",
			},
		},
	}

	for _, tt := range tests {
		tt := tt // escape: Using the variable on range scope `tt` in loop literal
		t.Run(tt.name, func(t *testing.T) {
			got := tagMap(tt.args.v)
			if diff := cmp.Diff(got, tt.want); diff != "" {
				t.Errorf("tagMap() = %v, want %v\n%s", got, tt.want, diff)
			}
		})
	}
}
